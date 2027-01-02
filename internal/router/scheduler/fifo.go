package scheduler

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/swaputil"
)

// defaultConcurrencyLimit caps simultaneous in-flight requests per model when
// the model config leaves concurrencyLimit unset.
const defaultConcurrencyLimit = 10

// defaultConcurrencyQueue is how many requests may wait in line for a model
// that is at its concurrencyLimit, when concurrencyQueue is unset. A request
// over the limit waits for a slot instead of getting a 429; only one past the
// line is refused.
const defaultConcurrencyQueue = 200

// maxRuleWaits is how many requests may wait because of a schedule rule. Each
// one keeps a web server thread of the builder in front of Argos busy, for as
// long as hours: without a limit, one app's waiting work stops every other
// request and the page.
const maxRuleWaits = 8

// activeSwap tracks one in-flight swap and the callers waiting on it.
type activeSwap struct {
	modelID string
	evict   []string
	waiters []HandlerReq
	started time.Time
}

// FIFO is the default scheduler. Requests are handled in a first-in, first-out order.
// To reduce swapping requests for a model that is already running will be handled
// immediately by the running process.
//
// Requests into this schedule are handled like this:
//
// A B C A B C --> A A B B C C
//
// The strategy is simple and reduces the number of swaps required.
type FIFO struct {
	name    string
	logger  *logmon.Monitor
	planner Swapper
	usage   UsageObserver // planner's UsageObserver, or nil
	cfg     config.FifoConfig
	effects Effects

	limits     map[string]int
	lines      map[string]int // how many may wait beyond the limit, per model
	active     map[string]*activeSwap
	reserved   map[string]int
	inFlight   map[string]int
	prefilling map[string]int // prefills in flight per model, from declared intent
	queued     []HandlerReq
	// slotWait holds requests for a model that is ready but serving its
	// concurrencyLimit already, in arrival order: one is served each time a
	// request to that model finishes.
	slotWait map[string][]HandlerReq
	// running counts each app's requests being answered per model, so the
	// line gives the next free slot to the app with the fewest.
	running map[string]map[string]int
	// served is when each app last got a slot on each model (a counter):
	// between apps with as many running, the one served longest ago goes.
	served map[string]map[string]uint64
	turn   uint64
}

// NewFIFO builds a FIFO scheduler. Per-model concurrency limits are derived
// from models: each model's ConcurrencyLimit overrides defaultConcurrencyLimit
// when set to a value greater than zero.
func NewFIFO(name string, logger *logmon.Monitor, planner Swapper, cfg config.FifoConfig, models map[string]config.ModelConfig, eff Effects) *FIFO {
	limits := make(map[string]int, len(models))
	lines := make(map[string]int, len(models))
	for id, mc := range models {
		limit := defaultConcurrencyLimit
		if mc.ConcurrencyLimit > 0 {
			limit = mc.ConcurrencyLimit
		}
		limits[id] = limit
		switch {
		case mc.ConcurrencyQueue < 0:
			lines[id] = 0 // no line: over the limit is refused at once
		case mc.ConcurrencyQueue > 0:
			lines[id] = mc.ConcurrencyQueue
		default:
			lines[id] = defaultConcurrencyQueue
		}
	}

	usage, _ := planner.(UsageObserver)

	return &FIFO{
		name:       name,
		logger:     logger,
		planner:    planner,
		usage:      usage,
		cfg:        cfg,
		effects:    eff,
		limits:     limits,
		lines:      lines,
		slotWait:   make(map[string][]HandlerReq),
		running:    make(map[string]map[string]int),
		served:     make(map[string]map[string]uint64),
		active:     make(map[string]*activeSwap),
		reserved:   make(map[string]int),
		inFlight:   make(map[string]int),
		prefilling: make(map[string]int),
	}
}

// OnRequest decides what to do with one incoming ServeHTTP request. It never
// blocks indefinitely: any work that has to wait (starting a process, stopping
// siblings, waiting for ready) is deferred to a swap goroutine and reported back
// via OnSwapDone.
//
// The decision tree, in order:
//
//  1. Unknown model — respond with ErrModelNotFound and move on.
//  2. A swap to the same model is already in flight — attach this waiter so
//     one swap serves all callers that asked for the same model.
//  3. Fast path — the target process is already ready, the planner sees
//     nothing to evict, and no in-flight swap is evicting it. Hand back its
//     ServeHTTP immediately.
//  4. Would collide with an in-flight swap (we'd stop their target, or they're
//     stopping us) — park in the queue for OnSwapDone to drain.
//  5. Would evict a process that is still handling requests — park in the
//     queue. OnServeDone will retry when the busy process drains.
//  6. Otherwise — start a new swap. This may run in parallel with other active
//     swaps when their evict sets don't intersect.
func (s *FIFO) OnRequest(req HandlerReq) {
	// (1) Unknown model.
	state, ok := s.effects.ModelState(req.Model)
	if !ok {
		s.logger.Debugf("%s: model %s not handled by this router", s.name, req.Model)
		s.rejectAdmission(req, ErrModelNotFound)
		return
	}

	if !s.admit(req) {
		return
	}

	// (2) Join an in-flight swap for the same model.
	if sw, ok := s.active[req.Model]; ok {
		s.logger.Debugf("%s: joining in-flight swap for model %s (%d waiters)", s.name, req.Model, len(sw.waiters)+1)
		sw.waiters = append(sw.waiters, req)
		return
	}

	// (2b) A decode does not start beside a prefill. They share the same slots, and
	// the two together finish slower than either would alone, so a declared
	// interactive request waits for the prefill to drain. A request that declares
	// nothing is never held: this only applies to what a caller states.
	if req.Intent == swaputil.IntentInteractive && s.prefilling[req.Model] > 0 {
		s.logger.Debugf("%s: holding request for model %s (prefill in flight)", s.name, req.Model)
		s.enqueue(req)
		return
	}

	running := s.runningSet(req.Model)
	evict := s.planner.EvictionFor(req.Model, running)

	// (3a) A request for another model has waited its limit for this one: this
	// model's new prompts queue behind it, so the model finishes what it has and
	// the waiter's model loads (no starving it while this one stays busy).
	if q, ok := s.overdueFor(req.Model, req); ok && state == process.StateReady && len(evict) == 0 {
		s.logger.Debugf("%s: queuing request for model %s behind %s (waited its limit)", s.name, req.Model, q.Model)
		s.enqueue(req)
		Marks.say(RequestID(req.Ctx), fmt.Sprintf("waits behind %s: a request for it has waited %.0f s, so it loads once %s finishes the prompt it is on", q.Model, time.Since(q.Arrived).Seconds(), req.Model))
		return
	}

	// (3) Fast path: ready, nothing to evict, and nobody is evicting us.
	if state == process.StateReady && len(evict) == 0 && !collidesWith(req.Model, evict, s.active) {
		s.logger.Debugf("%s: fast-path serving model %s (already ready)", s.name, req.Model)
		s.grantHandler(req, req.Model)
		return
	}

	// (3b) Held from Schedule -> Live, outside a rule's hours, or would unload a
	// model a rule keeps or one used a moment ago: wait, rechecked every second
	// (OnTick).
	if why := s.waitReason(req, state, evict); why != "" {
		if s.ruleHold(req, state, evict) != "" && s.ruleWaits() >= maxRuleWaits {
			s.grantError(req, swaputil.ConcurrencyLimitError{RetryAfter: 60, Message: fmt.Sprintf(
				"%d requests are already waiting for a busy model or a schedule rule, the most Argos holds. This one %s. Try again later.", maxRuleWaits, why)})
			return
		}
		s.logger.Debugf("%s: queuing request for model %s (%s)", s.name, req.Model, why)
		s.enqueue(req)
		Marks.say(RequestID(req.Ctx), why)
		return
	}

	// (4) Collision with an in-flight swap — queue.
	if collidesWith(req.Model, evict, s.active) {
		s.logger.Debugf("%s: queuing request for model %s (collides with in-flight swap)", s.name, req.Model)
		s.enqueue(req)
		Marks.say(RequestID(req.Ctx), "waiting for another model to finish loading")
		return
	}

	// (5) Would evict a busy process — queue until it drains. Busy covers serving a
	// request and having requests wait for it: a reload undoes both.
	if s.conflictsWithWork(evict, req) {
		s.logger.Debugf("%s: queuing request for model %s (would evict a process with work)", s.name, req.Model)
		s.enqueue(req)
		Marks.say(RequestID(req.Ctx), fmt.Sprintf("waiting for room: %s is busy and is not unloaded mid-request", strings.Join(evict, ", ")))
		return
	}

	// (6) Start a new (possibly parallel) swap.
	s.logger.Debugf("%s: starting swap for model %s, evicting %v", s.name, req.Model, evict)
	s.startSwap(req, evict, running)
}

// OnCancel removes a request whose client has disconnected from the queue and
// from every in-flight swap's waiters. If the request was the sole waiter of an
// active swap, the swap goroutine is left to complete on its own — OnSwapDone
// will find no waiters and simply clean up. This prevents drainQueue from ever
// starting a model load for a caller that is no longer there.
func (s *FIFO) OnCancel(req HandlerReq) {
	removed := false

	// Prune from the queue.
	if len(s.queued) > 0 {
		kept := s.queued[:0]
		for _, q := range s.queued {
			if q.Respond == req.Respond {
				removed = true
				s.release(q.Model)
				continue
			}
			kept = append(kept, q)
		}
		s.queued = kept
	}

	// Prune from the lines waiting for a free slot.
	for m, line := range s.slotWait {
		kept := line[:0]
		for _, w := range line {
			if w.Respond == req.Respond {
				removed = true
				s.release(w.Model)
				continue
			}
			kept = append(kept, w)
		}
		s.setLine(m, kept)
	}

	// Prune from any active swap's waiters.
	for _, sw := range s.active {
		filtered := sw.waiters[:0]
		for _, w := range sw.waiters {
			if w.Respond == req.Respond {
				removed = true
				s.release(w.Model)
				continue
			}
			filtered = append(filtered, w)
		}
		sw.waiters = filtered
	}

	if removed {
		s.logger.Debugf("%s: cancelled request for model %s pruned from scheduler", s.name, req.Model)
		broadcastQueuePositions(s.queued)
	}
}

// OnSwapDone fans the result out to every waiter that joined this swap, removes
// the swap from the active map, then walks the queue once, promoting any items
// that no longer collide with the remaining active set. FIFO order is preserved:
// items still blocked stay in place.
func (s *FIFO) OnSwapDone(ev SwapDone) {
	sw, ok := s.active[ev.ModelID]
	if !ok {
		return
	}
	delete(s.active, ev.ModelID)
	if s.usage != nil {
		s.usage.OnSwapDone(ev.ModelID, time.Since(sw.started), ev.Err)
	}

	// A load that failed on one machine: the planner may have another one
	// for the model, so its requests go round again instead of failing.
	retry := false
	if r, ok := s.planner.(Retrier); ok && ev.Err != nil {
		retry = r.RetryElsewhere(ev.ModelID)
	}
	for _, w := range sw.waiters {
		if retry && w.Ctx.Err() == nil {
			s.logger.Infof("%s: %s failed to load (%v); trying it on another machine", s.name, ev.ModelID, ev.Err)
			s.enqueue(w)
			continue
		}
		if ev.Err != nil {
			s.grantError(w, ev.Err)
		} else {
			s.grantHandler(w, ev.ModelID)
		}
	}

	s.drainQueue()
}

// OnServeDone decrements the per-model in-flight count and, when that drops to
// zero, retries the queue: requests whose swap was deferred because they would
// have evicted this (now-idle) process can now proceed.
func (s *FIFO) OnServeDone(ev ServeDoneEvent) {
	s.inFlight[ev.ModelID]--
	if byClient := s.running[ev.ModelID]; byClient != nil {
		if byClient[ev.Client]--; byClient[ev.Client] <= 0 {
			delete(byClient, ev.Client)
		}
	}
	if ev.Intent == swaputil.IntentPrefill {
		s.prefilling[ev.ModelID]--
		if s.prefilling[ev.ModelID] <= 0 {
			delete(s.prefilling, ev.ModelID)
			// A decode held behind this prefill can go now, even if other requests
			// are still in flight: the prefill it was waiting for is done.
			s.drainQueue()
		}
	}
	s.release(ev.ModelID)
	if s.usage != nil {
		s.usage.OnServeDone(ev.ModelID)
	}
	if o, ok := s.planner.(ClientObserver); ok {
		o.OnClientDone(ev.ModelID, ev.Client)
	}
	s.nextInLine(ev.ModelID)
	if s.inFlight[ev.ModelID] <= 0 {
		delete(s.inFlight, ev.ModelID)
		s.drainQueue()
	}
}

// OnUnload reconciles router-owned state with the impending Stop, performs the
// Stop (synchronously, via Effects) so callers of Unload remain blocked until
// each targeted process has exited, then drains the queue.
func (s *FIFO) OnUnload(targets []string, timeout time.Duration) {
	unloadErr := fmt.Errorf("%s: model unloaded", s.name)

	targetSet := make(map[string]bool, len(targets))
	for _, id := range targets {
		targetSet[id] = true
	}

	// Release waiters of any in-flight swap whose target is being unloaded.
	// The swap goroutine itself is left to finish on its own; when its
	// SwapDone arrives, OnSwapDone will find no entry in active and drop it.
	for id := range targetSet {
		sw, ok := s.active[id]
		if !ok {
			continue
		}
		for _, w := range sw.waiters {
			s.grantError(w, unloadErr)
		}
		delete(s.active, id)
	}

	// Drop queued requests addressed to unloaded models. Requests for other
	// models stay queued and may benefit from drainQueue at the end.
	if len(s.queued) > 0 {
		kept := s.queued[:0]
		for _, w := range s.queued {
			if targetSet[w.Model] {
				s.grantError(w, unloadErr)
				continue
			}
			kept = append(kept, w)
		}
		s.queued = kept
	}

	// Requests waiting for a slot on an unloaded model get the same error.
	for id := range targetSet {
		for _, w := range s.slotWait[id] {
			s.grantError(w, unloadErr)
		}
		delete(s.slotWait, id)
	}

	// Stop the targeted processes. Done synchronously so Unload's caller can
	// rely on "after Unload returns, the process is stopped". inFlight is
	// intentionally NOT cleared here: each dying handler will fire its tracked
	// serve and reach OnServeDone in the normal way.
	s.effects.StopProcesses(timeout, targets)

	// Removing entries from active above may have unblocked queued requests
	// that previously collided with the now-cancelled swaps.
	s.drainQueue()
}

// OnShutdown grants err to every waiter still held by the scheduler.
func (s *FIFO) OnShutdown(err error) {
	for _, sw := range s.active {
		for _, w := range sw.waiters {
			s.grantError(w, err)
		}
	}
	for _, w := range s.queued {
		s.grantError(w, err)
	}
	for _, line := range s.slotWait {
		for _, w := range line {
			s.grantError(w, err)
		}
	}
	s.slotWait = make(map[string][]HandlerReq)
}

// grantHandler hands the caller a tracked handler for modelID and, only if the
// caller was still there to receive it, bumps the in-flight count. Incrementing
// when the grant failed would strand the counter and block future evictions.
// Concurrency-limit rejection happens earlier in admit, before a request can
// start the loading stream.
func (s *FIFO) grantHandler(req HandlerReq, modelID string) {
	if err := swaputil.SetReqData(req.Ctx, "fifo_priority", strconv.Itoa(s.cfg.Priority[req.Model])); err != nil {
		s.logger.Debugf("failed to set fifo_priority metadata: %v", err)
	}

	if s.inFlight[modelID] >= s.limit(modelID) {
		// at its limit: wait in line for a request to it to finish (nextInLine)
		s.setLine(modelID, append(s.slotWait[modelID], req))
		Marks.say(RequestID(req.Ctx), fmt.Sprintf("waiting for a free slot: %s is answering %d requests at once, its limit (concurrencyLimit)", modelID, s.inFlight[modelID]))
		s.logger.Debugf("%s: request for model %s waits for a slot (%d in line)", s.name, modelID, len(s.slotWait[modelID]))
		return
	}
	Marks.say(RequestID(req.Ctx), "")
	if s.effects.GrantServe(req, modelID) {
		s.inFlight[modelID]++
		if s.running[modelID] == nil {
			s.running[modelID] = map[string]int{}
		}
		s.running[modelID][req.Client]++
		if s.served[modelID] == nil {
			s.served[modelID] = map[string]uint64{}
		}
		s.turn++
		s.served[modelID][req.Client] = s.turn
		if req.Intent == swaputil.IntentPrefill {
			s.prefilling[modelID]++
		}
		if s.usage != nil {
			s.usage.OnServeStart(modelID)
		}
		if o, ok := s.planner.(ClientObserver); ok {
			o.OnClientStart(modelID, req.Client, Marks.Low(RequestID(req.Ctx)))
		}
	} else {
		s.release(modelID)
	}
}

// grantError reports a post-admission error to the caller and releases the
// request's reserved concurrency slot.
func (s *FIFO) grantError(req HandlerReq, err error) {
	s.release(req.Model)
	s.effects.GrantError(req, err)
}

// admit performs the pre-stream admission handshake. Accepted requests reserve
// one future serving slot until they serve, cancel while waiting, or receive a
// post-admission error.
func (s *FIFO) admit(req HandlerReq) bool {
	if s.reserved[req.Model] >= s.limit(req.Model)+s.line(req.Model) {
		msg := "Too many requests"
		if s.line(req.Model) > 0 {
			msg = fmt.Sprintf("Too many requests: %d running and %d waiting for %s already", s.limit(req.Model), s.line(req.Model), req.Model)
		}
		s.rejectAdmission(req, swaputil.ConcurrencyLimitError{Message: msg})
		return false
	}
	if !sendAdmission(req, nil) {
		return false
	}
	s.reserved[req.Model]++
	return true
}

func (s *FIFO) rejectAdmission(req HandlerReq, err error) {
	sendAdmission(req, err)
}

func sendAdmission(req HandlerReq, err error) bool {
	if req.Admit == nil {
		return true
	}
	done := reqDone(req)
	select {
	case <-done:
		return false
	default:
	}
	select {
	case req.Admit <- err:
		return true
	case <-done:
		return false
	}
}

func reqDone(req HandlerReq) <-chan struct{} {
	if req.Ctx == nil {
		return nil
	}
	return req.Ctx.Done()
}

func (s *FIFO) release(modelID string) {
	if s.reserved[modelID] <= 0 {
		panic(fmt.Sprintf("%s: release without reservation for model %s", s.name, modelID))
	}
	s.reserved[modelID]--
	if s.reserved[modelID] == 0 {
		delete(s.reserved, modelID)
	}
}

// limit returns the per-model concurrency cap, defaulting to
// defaultConcurrencyLimit when the model has no explicit entry.
func (s *FIFO) limit(modelID string) int {
	if l, ok := s.limits[modelID]; ok {
		return l
	}
	return defaultConcurrencyLimit
}

// line is how many requests may wait for a free slot on modelID.
func (s *FIFO) line(modelID string) int {
	if l, ok := s.lines[modelID]; ok {
		return l
	}
	return defaultConcurrencyQueue
}

// setLine stores a model's waiting line and tells each waiter its place.
func (s *FIFO) setLine(modelID string, line []HandlerReq) {
	if len(line) == 0 {
		delete(s.slotWait, modelID)
		return
	}
	s.slotWait[modelID] = line
	broadcastQueuePositions(line)
}

// nextInLine serves the requests waiting for a slot on modelID while it has
// free slots, oldest first. The model is ready: it just finished a request.
func (s *FIFO) nextInLine(modelID string) {
	for len(s.slotWait[modelID]) > 0 && s.inFlight[modelID] < s.limit(modelID) {
		line := s.slotWait[modelID]
		i := s.fairest(modelID, line)
		next := line[i]
		s.setLine(modelID, append(append([]HandlerReq{}, line[:i]...), line[i+1:]...))
		if st, ok := s.effects.ModelState(modelID); !ok || st != process.StateReady {
			// it stopped meanwhile: go through the whole decision again
			s.enqueue(next)
			s.drainQueue()
			continue
		}
		s.grantHandler(next, modelID)
	}
}

// fairest picks who in a model's line gets the free slot: the request whose
// app has the fewest requests being answered on the model right now; between
// those, the app served longest ago; then the oldest request. One app's burst
// then cannot keep another app waiting: apps take turns as slots free up.
// With one app it is plain arrival order.
func (s *FIFO) fairest(modelID string, line []HandlerReq) int {
	best := 0
	for i := 1; i < len(line); i++ {
		a, b := line[i], line[best]
		ra, rb := s.running[modelID][a.Client], s.running[modelID][b.Client]
		if ra != rb {
			if ra < rb {
				best = i
			}
			continue
		}
		if sa, sb := s.served[modelID][a.Client], s.served[modelID][b.Client]; sa < sb {
			best = i
		}
	}
	return best
}

// startSwap records the swap as active and launches it via Effects. running is
// the set EvictionFor saw, forwarded to OnSwapStart so the planner logs against
// the same picture it decided on.
func (s *FIFO) startSwap(initial HandlerReq, evict, running []string) {
	Marks.say(RequestID(initial.Ctx), "")
	s.active[initial.Model] = &activeSwap{
		modelID: initial.Model,
		evict:   evict,
		waiters: []HandlerReq{initial},
		started: time.Now(),
	}
	s.planner.OnSwapStart(initial.Model, running)
	s.effects.StartSwap(initial.Model, evict)
}

// enqueue inserts req into the queue in priority order: it goes just before the
// first queued item whose priority is strictly lower, so higher-priority models
// are serviced first while equal-priority requests keep their arrival (FIFO)
// order. Priorities come from the FifoConfig; unlisted models default to 0.
func (s *FIFO) enqueue(req HandlerReq) {
	p := s.cfg.Priority[req.Model]
	i := len(s.queued)
	for j, q := range s.queued {
		if s.cfg.Priority[q.Model] < p {
			i = j
			break
		}
	}
	s.queued = append(s.queued, HandlerReq{})
	copy(s.queued[i+1:], s.queued[i:])
	s.queued[i] = req
	broadcastQueuePositions(s.queued)
}

// drainQueue walks the queued requests in order, re-running the OnRequest
// decision tree against the (now smaller) active set. Items that can now start
// or join become satisfied; items still blocked remain queued in original order
// so they get another chance on the next swap completion.
func (s *FIFO) drainQueue() {
	if len(s.queued) == 0 {
		return
	}
	pending := s.queued
	var remaining []HandlerReq
	for _, req := range pending {
		state, ok := s.effects.ModelState(req.Model)
		if !ok {
			s.grantError(req, ErrModelNotFound)
			continue
		}
		if sw, ok := s.active[req.Model]; ok {
			s.logger.Debugf("%s: queued request for model %s now joining in-flight swap", s.name, req.Model)
			sw.waiters = append(sw.waiters, req)
			continue
		}
		running := s.runningSet(req.Model)
		evict := s.planner.EvictionFor(req.Model, running)
		if _, behind := s.overdueFor(req.Model, req); behind && state == process.StateReady && len(evict) == 0 {
			remaining = append(remaining, req)
			continue
		}
		if state == process.StateReady && len(evict) == 0 && !collidesWith(req.Model, evict, s.active) {
			s.logger.Debugf("%s: queued request for model %s now served fast-path", s.name, req.Model)
			s.grantHandler(req, req.Model)
			continue
		}
		if why := s.waitReason(req, state, evict); why != "" {
			if s.tooLong(req) && s.ruleHold(req, state, evict) != "" {
				s.grantError(req, swaputil.ConcurrencyLimitError{RetryAfter: 60, Message: fmt.Sprintf(
					"busy, try later: this request waited %.0f s and %s", time.Since(req.Arrived).Seconds(), why)})
				continue
			}
			Marks.say(RequestID(req.Ctx), why)
			remaining = append(remaining, req)
			continue
		}
		if collidesWith(req.Model, evict, s.active) {
			remaining = append(remaining, req)
			continue
		}
		if s.conflictsWithWork(evict, req) {
			remaining = append(remaining, req)
			continue
		}
		s.logger.Debugf("%s: queued request for model %s now starting swap, evicting %v", s.name, req.Model, evict)
		s.startSwap(req, evict, running)
	}
	s.queued = remaining
	broadcastQueuePositions(s.queued)
}

// waitReason says why req must wait rather than unload evict, or "": a person
// held it, or a model it would unload was used a moment ago and stays loaded
// for the next prompt of its chat (unless the request was sent on).
func (s *FIFO) waitReason(req HandlerReq, state process.ProcessState, evict []string) string {
	id := RequestID(req.Ctx)
	forced := id != "" && Marks.Forced(id)
	if why := s.ruleHold(req, state, evict); why != "" {
		return why
	}
	if len(evict) == 0 {
		return ""
	}
	if id != "" && Marks.Held(id) {
		return fmt.Sprintf("held: it would unload %s; Release or Go next lets it", strings.Join(evict, ", "))
	}
	sl, ok := s.planner.(StaysLoaded)
	if !ok || forced || (id != "" && Marks.Urged(id)) || s.overdue(req) {
		return ""
	}
	for _, m := range evict {
		if stay, left := sl.StaysLoaded(m); stay {
			return fmt.Sprintf("waits for %s: it was used moments ago and stays loaded %.0f s more for its next prompt (Go next unloads it now)", m, min(left, s.leftOfMaxWait(req)))
		}
	}
	return ""
}

// tooLong: req has waited as long as the planner lets a request wait.
func (s *FIFO) tooLong(req HandlerReq) bool {
	g, ok := s.planner.(GiveUpLimit)
	if !ok {
		return false
	}
	limit := g.GiveUp()
	return limit > 0 && !req.Arrived.IsZero() && time.Since(req.Arrived) >= limit
}

// ruleHold says which schedule rule makes req wait, or "": outside its hours,
// or it would unload a model a rule keeps. Go next passes both.
func (s *FIFO) ruleHold(req HandlerReq, state process.ProcessState, evict []string) string {
	id := RequestID(req.Ctx)
	if id != "" && Marks.Forced(id) {
		return ""
	}
	if g, ok := s.planner.(HoursGate); ok && state != process.StateReady {
		if why := g.HoursHold(req.Model, req.Client, id != "" && Marks.Low(id)); why != "" {
			return why
		}
	}
	if len(evict) == 0 || (id != "" && Marks.Held(id)) {
		return ""
	}
	if k, ok := s.planner.(Keeper); ok {
		if kept := k.KeptFrom(req.Model, req.Client, evict); len(kept) > 0 {
			return fmt.Sprintf("waits for %s: it is busy or a schedule rule keeps it on its GPU (Go next unloads it now)", strings.Join(kept, ", "))
		}
	}
	return ""
}

// ruleWaits counts the queued requests a schedule rule makes wait now.
func (s *FIFO) ruleWaits() int {
	n := 0
	for _, q := range s.queued {
		state, _ := s.effects.ModelState(q.Model)
		if s.ruleHold(q, state, s.planner.EvictionFor(q.Model, s.runningSet(q.Model))) != "" {
			n++
		}
	}
	return n
}

// maxWait is how long a request waits for a model that stays loaded, at most
// (the planner's WaitLimit), or 0 for no limit.
func (s *FIFO) maxWait() time.Duration {
	if wl, ok := s.planner.(WaitLimit); ok {
		return wl.MaxWait()
	}
	return 0
}

// overdue: req has waited its limit, so a model staying loaded no longer holds
// it, and queued requests that came after it no longer count as work against
// unloading their model.
func (s *FIFO) overdue(req HandlerReq) bool {
	limit := s.maxWait()
	return limit > 0 && !req.Arrived.IsZero() && time.Since(req.Arrived) >= limit
}

// leftOfMaxWait is how long req may still be held, for its waiting note.
func (s *FIFO) leftOfMaxWait(req HandlerReq) float64 {
	limit := s.maxWait()
	if limit <= 0 || req.Arrived.IsZero() {
		return math.Inf(1)
	}
	return max(0, (limit - time.Since(req.Arrived)).Seconds())
}

// overdueFor returns the queued request, for a model other than model, that
// has waited its limit and would unload model to load. Requests for model
// itself (other than self) then queue behind it rather than keep model busy.
func (s *FIFO) overdueFor(model string, self HandlerReq) (HandlerReq, bool) {
	if s.maxWait() <= 0 {
		return HandlerReq{}, false
	}
	for _, q := range s.queued {
		if q.Model == model || (self.Respond != nil && q.Respond == self.Respond) || !s.overdue(q) {
			continue
		}
		if id := RequestID(q.Ctx); id != "" && Marks.Held(id) {
			continue // held by a person: it does not push anything out
		}
		if g, ok := s.planner.(HoursGate); ok && !Marks.Forced(RequestID(q.Ctx)) {
			if st, _ := s.effects.ModelState(q.Model); st != process.StateReady && g.HoursHold(q.Model, q.Client, false) != "" {
				continue // it waits for its hours: nothing is held up for it
			}
		}
		evict := s.planner.EvictionFor(q.Model, s.runningSet(q.Model))
		if k, ok := s.planner.(Keeper); ok && (q.Ctx == nil || !Marks.Forced(RequestID(q.Ctx))) && len(k.KeptFrom(q.Model, q.Client, evict)) > 0 {
			continue // it waits for a kept model: that one is not held up for it
		}
		if containsString(evict, model) {
			return q, true
		}
	}
	return HandlerReq{}, false
}

// OnTick rechecks the queue: a hold released, or a model's stay-loaded time
// run out, frees requests without any other event to wake them.
func (s *FIFO) OnTick() {
	if len(s.queued) > 0 {
		s.drainQueue()
	}
}

// Status implements Reporter.
func (s *FIFO) Status() Status {
	now := time.Now()
	st := Status{InFlight: make(map[string]int, len(s.inFlight))}
	for i, q := range s.queued {
		st.Queued = append(st.Queued, QueuedStatus{Model: q.Model, Position: i + 1, Waited: now.Sub(q.Arrived)})
	}
	for _, line := range s.slotWait {
		for i, q := range line {
			st.Queued = append(st.Queued, QueuedStatus{Model: q.Model, Position: len(s.queued) + i + 1, Waited: now.Sub(q.Arrived)})
		}
	}
	for _, sw := range s.active {
		st.Swaps = append(st.Swaps, SwapStatus{
			Model: sw.modelID, Evict: append([]string(nil), sw.evict...),
			Waiters: len(sw.waiters), Elapsed: now.Sub(sw.started),
		})
	}
	sort.Slice(st.Swaps, func(i, j int) bool { return st.Swaps[i].Model < st.Swaps[j].Model })
	for id, n := range s.inFlight {
		st.InFlight[id] = n
	}
	return st
}

// runningSet is the live model set handed to the Swapper: every process the
// baseRouter reports as running, unioned with the targets of in-flight swaps
// (excluding excludeActive, the model whose own swap is being decided — its
// in-flight entry must not count as "already running"). The result is sorted so
// eviction decisions derived from it are deterministic.
func (s *FIFO) runningSet(excludeActive string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(id string) {
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for id := range s.effects.RunningModels() {
		add(id)
	}
	for _, id := range activeTargets(s.active, excludeActive) {
		add(id)
	}
	sort.Strings(out)
	return out
}

// activeTargets returns the IDs of every in-flight swap target except exclude.
// The planner uses this to account for models committed to but not yet reflected
// in process state.
func activeTargets(active map[string]*activeSwap, exclude string) []string {
	if len(active) == 0 {
		return nil
	}
	out := make([]string, 0, len(active))
	for id := range active {
		if id == exclude {
			continue
		}
		out = append(out, id)
	}
	return out
}

// collidesWith reports whether a new swap with this target and evict set can
// safely run alongside the currently active swaps. Same-target callers should
// JOIN (handled before this) — they do not collide with themselves.
func collidesWith(target string, evict []string, active map[string]*activeSwap) bool {
	for id, sw := range active {
		if id == target {
			continue
		}
		if containsString(evict, id) {
			return true
		}
		if containsString(sw.evict, target) {
			return true
		}
		if slicesOverlap(evict, sw.evict) {
			return true
		}
	}
	return false
}

// slicesOverlap reports whether xs and ys share any common element.
func slicesOverlap(xs, ys []string) bool {
	for _, x := range xs {
		if containsString(ys, x) {
			return true
		}
	}
	return false
}

// conflictsWithInFlight reports whether any model in evict is still handling
// requests. Stopping a busy process would cancel its callers' connections, so
// the scheduler defers the swap until those callers finish.
func conflictsWithInFlight(evict []string, inFlight map[string]int) bool {
	for _, m := range evict {
		if inFlight[m] > 0 {
			return true
		}
	}
	return false
}

// conflictsWithWork reports whether any model about to be stopped is busy. Busy
// means serving a request, and busy also means having requests waiting for it:
// evicting a model somebody is waiting for makes those waiters sit through a
// reload as well, which is the sawtooth this scheduler exists to avoid - one
// decode, evict, reload, one decode, evict.
//
// serving is the model whose request is being admitted right now: its own wait is
// ending, so its queue entry must not count against it. A model that is already
// stopped is never busy either: leaving it stopped costs nothing.
func (s *FIFO) conflictsWithWork(evict []string, req HandlerReq) bool {
	serving := req.Model
	if conflictsWithInFlight(evict, s.inFlight) {
		return true
	}
	for _, m := range evict {
		if len(s.slotWait[m]) > 0 {
			return true // requests wait in line for it: unloading it makes them wait for a reload too
		}
	}
	late := s.overdue(req) // it waited its limit: requests that came after it wait their turn
	for _, q := range s.queued {
		if q.Model == serving || !containsString(evict, q.Model) {
			continue
		}
		if late && q.Arrived.After(req.Arrived) {
			continue
		}
		if st, ok := s.effects.ModelState(q.Model); ok && st == process.StateStopped {
			continue
		}
		return true
	}
	return false
}

func containsString(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// broadcastQueuePositions sends each queued request its current 1-indexed
// position. Sends are non-blocking: if the channel is full, the old value is
// drained first so the consumer always sees the latest position.
func broadcastQueuePositions(queued []HandlerReq) {
	for i, req := range queued {
		pos := i + 1
		select {
		case req.PositionCh <- pos:
		default:
			select {
			case <-req.PositionCh:
			default:
			}
			select {
			case req.PositionCh <- pos:
			default:
			}
		}
	}
}
