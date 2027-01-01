package scheduler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/swaputil"
	"github.com/stretchr/testify/assert"
)

// FIFO methods all run on the router's single run-loop goroutine, so these
// tests drive them directly and synchronously. A swap is "completed" by calling
// OnSwapDone, a served request "finishes" by calling OnServeDone — exactly the
// events the run loop would deliver. fakeEffects records every side-effect and
// stubPlanner supplies a fixed eviction set per target.

// stubPlanner returns a fixed eviction list per target.
type stubPlanner struct {
	evict  map[string][]string
	onPlan func()
	ready  bool // ReadyStays
}

func (s *stubPlanner) ReadyStays() bool { return s.ready }

func (s *stubPlanner) EvictionFor(target string, _ []string) []string {
	if s.onPlan != nil {
		s.onPlan()
	}
	if s.evict == nil {
		return nil
	}
	return s.evict[target]
}

func (s *stubPlanner) OnSwapStart(string, []string) {}

// grantRec is one GrantError / GrantServe call. err!=nil marks an error grant;
// otherwise it is a serve grant and serve reports whether the caller received it.
type grantRec struct {
	model string
	err   error
	serve bool
}

type startRec struct {
	model string
	evict []string
}

type stopRec struct {
	timeout time.Duration
	ids     []string
}

// fakeEffects is an in-memory scheduler.Effects. Tests program process states
// and GrantServe outcomes, then assert on the recorded calls.
type fakeEffects struct {
	states       map[string]process.ProcessState // model -> state; missing => not handled
	serveResult  map[string]bool                 // GrantServe return per model (default true)
	lastServeReq HandlerReq

	starts []startRec
	grants []grantRec
	stops  []stopRec
}

func newFakeEffects() *fakeEffects {
	return &fakeEffects{
		states:      map[string]process.ProcessState{},
		serveResult: map[string]bool{},
	}
}

func (f *fakeEffects) ModelState(modelID string) (process.ProcessState, bool) {
	st, ok := f.states[modelID]
	return st, ok
}

func (f *fakeEffects) RunningModels() map[string]process.ProcessState {
	out := make(map[string]process.ProcessState)
	for id, st := range f.states {
		if st == process.StateStopped || st == process.StateShutdown {
			continue
		}
		out[id] = st
	}
	return out
}

func (f *fakeEffects) StartSwap(modelID string, evict []string) {
	f.starts = append(f.starts, startRec{model: modelID, evict: evict})
}

func (f *fakeEffects) GrantError(req HandlerReq, err error) {
	f.grants = append(f.grants, grantRec{model: req.Model, err: err})
}

func (f *fakeEffects) GrantServe(req HandlerReq, modelID string) bool {
	ok := true
	if v, set := f.serveResult[modelID]; set {
		ok = v
	}
	f.lastServeReq = req
	f.grants = append(f.grants, grantRec{model: modelID, serve: ok})
	return ok
}

func (f *fakeEffects) StopProcesses(timeout time.Duration, ids []string) {
	f.stops = append(f.stops, stopRec{timeout: timeout, ids: ids})
}

// served counts grants that handed modelID a handler and were received.
func (f *fakeEffects) served(modelID string) int {
	n := 0
	for _, g := range f.grants {
		if g.err == nil && g.serve && g.model == modelID {
			n++
		}
	}
	return n
}

// errored counts error grants, optionally filtered by model ("" = any).
func (f *fakeEffects) errored(model string) int {
	n := 0
	for _, g := range f.grants {
		if g.err != nil && (model == "" || g.model == model) {
			n++
		}
	}
	return n
}

// startsFor counts StartSwap calls for modelID.
func (f *fakeEffects) startsFor(modelID string) int {
	n := 0
	for _, s := range f.starts {
		if s.model == modelID {
			n++
		}
	}
	return n
}

func newFIFO(planner Swapper, eff Effects) *FIFO {
	return NewFIFO("test", logmon.NewWriter(io.Discard), planner, config.FifoConfig{}, nil, eff)
}

func req(model string) HandlerReq {
	return HandlerReq{
		Model: model,
		Ctx:   context.Background(),
		Admit: make(chan error, 1),
	}
}

// reqCh creates a HandlerReq with a unique Respond channel so OnCancel can
// identify it among queued requests and swap waiters.
func reqCh(model string) HandlerReq {
	r := req(model)
	r.Respond = make(chan HandlerResp, 1)
	return r
}

func admitErr(t *testing.T, req HandlerReq) error {
	t.Helper()
	select {
	case err := <-req.Admit:
		return err
	default:
		t.Fatal("admission result not sent")
		return nil
	}
}

func assertAdmitted(t *testing.T, req HandlerReq) {
	t.Helper()
	if err := admitErr(t, req); err != nil {
		t.Fatalf("admission err=%v want nil", err)
	}
}

func assertAdmission429(t *testing.T, req HandlerReq) {
	t.Helper()
	var httpErr swaputil.HTTPError
	err := admitErr(t, req)
	if !errors.As(err, &httpErr) {
		t.Fatalf("admission err=%v want HTTPError", err)
	}
	if httpErr.StatusCode() != http.StatusTooManyRequests {
		t.Fatalf("StatusCode()=%d want 429", httpErr.StatusCode())
	}
	if httpErr.Header().Get("Retry-After") == "" {
		t.Fatal("missing Retry-After header")
	}
}

func TestFIFO_SendAdmission_CancelledContextWins(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	r := HandlerReq{
		Ctx:   ctx,
		Admit: make(chan error, 1),
	}

	if sendAdmission(r, nil) {
		t.Fatal("sendAdmission returned true for cancelled request")
	}
	select {
	case err := <-r.Admit:
		t.Fatalf("admission sent after cancellation: %v", err)
	default:
	}
}

func TestFIFO_SendAdmission_NilAdmitPreservesExistingBehavior(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if !sendAdmission(HandlerReq{Ctx: ctx}, nil) {
		t.Fatal("nil Admit should preserve existing accepted behavior")
	}
}

func TestFIFO_ReleaseWithoutReservationPanics(t *testing.T) {
	s := newFIFO(&stubPlanner{}, newFakeEffects())

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("release without reservation did not panic")
		}
	}()
	s.release("a")
}

func TestFIFO_FastPath(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)

	s.OnRequest(req("a"))

	if got := eff.startsFor("a"); got != 0 {
		t.Errorf("StartSwap calls=%d want 0 (fast path should not swap)", got)
	}
	if got := eff.served("a"); got != 1 {
		t.Errorf("served(a)=%d want 1", got)
	}
}

func TestFIFO_GrantSetsPriorityMetadata(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	cfg := config.FifoConfig{Priority: map[string]int{"a": 7}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, cfg, nil, eff)

	ctx := swaputil.SetContext(context.Background(), swaputil.ReqContextData{ModelID: "a", Metadata: make(map[string]string)})
	s.OnRequest(HandlerReq{Model: "a", Ctx: ctx})

	if got := eff.served("a"); got != 1 {
		t.Fatalf("served(a)=%d want 1", got)
	}
	data, ok := swaputil.ReadContext(eff.lastServeReq.Ctx)
	if !ok {
		t.Fatal("context data missing from granted request")
	}
	if data.Metadata["fifo_priority"] != "7" {
		t.Errorf("fifo_priority = %q, want 7", data.Metadata["fifo_priority"])
	}
}

func TestFIFO_ModelNotFound(t *testing.T) {
	eff := newFakeEffects() // no states => model unknown
	s := newFIFO(&stubPlanner{}, eff)

	r := req("ghost")
	s.OnRequest(r)

	if got := len(eff.starts); got != 0 {
		t.Errorf("StartSwap calls=%d want 0", got)
	}
	if got := eff.errored("ghost"); got != 0 {
		t.Fatalf("error grants=%d want 0 for admission rejection", got)
	}
	if err := admitErr(t, r); !errors.Is(err, ErrModelNotFound) {
		t.Errorf("admission err=%v want ErrModelNotFound", err)
	}
}

func TestFIFO_OnDemandStartThenServe(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff)

	s.OnRequest(req("a"))
	if got := eff.startsFor("a"); got != 1 {
		t.Fatalf("StartSwap(a)=%d want 1", got)
	}
	if got := eff.served("a"); got != 0 {
		t.Errorf("served(a)=%d want 0 before swap completes", got)
	}

	// Swap finishes, model is now ready.
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})

	if got := eff.served("a"); got != 1 {
		t.Errorf("served(a)=%d want 1 after swap done", got)
	}
}

func TestFIFO_JoinInFlightSwap(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff)

	s.OnRequest(req("a")) // starts swap
	s.OnRequest(req("a")) // joins
	s.OnRequest(req("a")) // joins

	if got := eff.startsFor("a"); got != 1 {
		t.Fatalf("StartSwap(a)=%d want 1 (all three share one swap)", got)
	}

	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})

	if got := eff.served("a"); got != 3 {
		t.Errorf("served(a)=%d want 3 (one swap serves all waiters)", got)
	}
}

func TestFIFO_SwapDoneError_FailsAllWaiters(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff)

	s.OnRequest(req("a"))
	s.OnRequest(req("a"))

	s.OnSwapDone(SwapDone{ModelID: "a", Err: errors.New("boom")})

	if eff.served("a") != 0 {
		t.Errorf("served(a)=%d want 0 on swap error", eff.served("a"))
	}
	if eff.errored("a") != 2 {
		t.Errorf("errored(a)=%d want 2 (both waiters fail)", eff.errored("a"))
	}
}

// TestFIFO_QueueOnEvictionCollision covers a request whose target evicts the
// model currently being swapped: it must queue until that swap finishes AND its
// served request drains, because starting it would stop a busy process.
func TestFIFO_QueueOnEvictionCollision(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	// Loading b evicts a.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	s.OnRequest(req("a")) // StartSwap(a)
	s.OnRequest(req("b")) // collides with a's in-flight swap -> queue
	if got := eff.startsFor("b"); got != 0 {
		t.Fatalf("b started early: StartSwap(b)=%d want 0", got)
	}

	// a becomes ready and is granted (now serving, inFlight[a]=1).
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})
	if got := eff.startsFor("b"); got != 0 {
		t.Fatalf("b started while a is serving: StartSwap(b)=%d want 0", got)
	}

	// a's request finishes -> a no longer in-flight -> b may now swap.
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if got := eff.startsFor("b"); got != 1 {
		t.Fatalf("StartSwap(b)=%d want 1 after a drained", got)
	}
	if got := eff.starts[len(eff.starts)-1].evict; len(got) != 1 || got[0] != "a" {
		t.Errorf("b swap evict=%v want [a]", got)
	}
}

// TestFIFO_DisjointSwapsRunInParallel verifies two requests with
// non-conflicting evict sets both start without waiting for each other.
func TestFIFO_DisjointSwapsRunInParallel(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff) // empty evicts

	s.OnRequest(req("a"))
	s.OnRequest(req("b"))

	if eff.startsFor("a") != 1 || eff.startsFor("b") != 1 {
		t.Fatalf("StartSwap a=%d b=%d want 1 each (parallel)", eff.startsFor("a"), eff.startsFor("b"))
	}
}

// TestFIFO_OverlappingEvictSetsDoNotRunInParallel verifies two swaps with
// different targets that evict the *same* model do not run concurrently: the
// second must queue rather than double-evict the shared model. Neither target is
// in the other's evict set, so this is only caught by the evict-set overlap
// check in collidesWith.
func TestFIFO_OverlappingEvictSetsDoNotRunInParallel(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	eff.states["x"] = process.StateReady // shared eviction target, running
	// Loading a or b both require evicting x.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"a": {"x"}, "b": {"x"}}}, eff)

	s.OnRequest(req("a")) // StartSwap(a, [x])
	s.OnRequest(req("b")) // overlaps a's evict set ([x]) -> queue
	if eff.startsFor("a") != 1 {
		t.Fatalf("StartSwap(a)=%d want 1", eff.startsFor("a"))
	}
	if got := eff.startsFor("b"); got != 0 {
		t.Fatalf("b started in parallel while a evicts x: StartSwap(b)=%d want 0", got)
	}

	// a's swap completes and x is gone; b can now evict nothing and start.
	eff.states["a"] = process.StateReady
	eff.states["x"] = process.StateStopped
	s.OnSwapDone(SwapDone{ModelID: "a"})
	if got := eff.startsFor("b"); got != 1 {
		t.Fatalf("StartSwap(b)=%d want 1 after a's swap drained", got)
	}
}

// TestFIFO_QueueDrainPromotesMultiple verifies completing one swap unblocks
// every queued request that no longer collides — they all start together.
func TestFIFO_QueueDrainPromotesMultiple(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	eff.states["c"] = process.StateStopped
	// a's swap evicts both b and c; b and c evict nothing.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"a": {"b", "c"}}}, eff)

	s.OnRequest(req("a")) // StartSwap(a, [b,c])
	s.OnRequest(req("b")) // collides (in a's evict set) -> queue
	s.OnRequest(req("c")) // collides -> queue
	if eff.startsFor("b") != 0 || eff.startsFor("c") != 0 {
		t.Fatalf("b/c started early")
	}

	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})

	// b and c have empty evict sets and don't evict a, so both start now.
	if eff.startsFor("b") != 1 || eff.startsFor("c") != 1 {
		t.Fatalf("StartSwap b=%d c=%d want 1 each after a done", eff.startsFor("b"), eff.startsFor("c"))
	}
	if eff.served("a") != 1 {
		t.Errorf("served(a)=%d want 1", eff.served("a"))
	}
}

// TestFIFO_QueueCollation verifies duplicate requests collapse into one swap
// per model: the second request for each model joins the active swap (at arrival
// or at drain time) rather than triggering its own swap.
func TestFIFO_QueueCollation(t *testing.T) {
	eff := newFakeEffects()
	for _, id := range []string{"a", "b", "c"} {
		eff.states[id] = process.StateStopped
	}
	// Each model evicts the other two: all swaps are mutually exclusive.
	s := newFIFO(&stubPlanner{evict: map[string][]string{
		"a": {"b", "c"},
		"b": {"a", "c"},
		"c": {"a", "b"},
	}}, eff)

	for _, id := range []string{"a", "b", "c", "a", "b", "c"} {
		s.OnRequest(req(id))
	}

	// Drain a, then its served requests, which promotes b; repeat for b -> c.
	drain := func(model string, waiters int) {
		eff.states[model] = process.StateReady
		s.OnSwapDone(SwapDone{ModelID: model})
		for i := 0; i < waiters; i++ {
			s.OnServeDone(ServeDoneEvent{ModelID: model})
		}
	}
	drain("a", 2)
	drain("b", 2)
	drain("c", 2)

	for _, id := range []string{"a", "b", "c"} {
		if got := eff.startsFor(id); got != 1 {
			t.Errorf("StartSwap(%s)=%d want 1 (collation)", id, got)
		}
		if got := eff.served(id); got != 2 {
			t.Errorf("served(%s)=%d want 2", id, got)
		}
	}
}

// TestFIFO_NoSwapWhileServing verifies a model still handling requests is not
// evicted: the evicting request waits until every in-flight request drains.
func TestFIFO_NoSwapWhileServing(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	eff.states["b"] = process.StateStopped
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	s.OnRequest(req("a")) // fast path, inFlight[a]=1
	s.OnRequest(req("a")) // fast path, inFlight[a]=2
	s.OnRequest(req("b")) // would evict busy a -> queue
	if eff.startsFor("b") != 0 {
		t.Fatalf("b started while a serving")
	}

	s.OnServeDone(ServeDoneEvent{ModelID: "a"}) // inFlight[a]=1
	if eff.startsFor("b") != 0 {
		t.Fatalf("b started while a still serving one request")
	}

	s.OnServeDone(ServeDoneEvent{ModelID: "a"}) // inFlight[a]=0
	if eff.startsFor("b") != 1 {
		t.Fatalf("StartSwap(b)=%d want 1 after a fully drained", eff.startsFor("b"))
	}
}

// TestFIFO_NoSwapWhileQueued verifies the queued half of the same rule. A model
// with nothing in flight is still not idle if requests are waiting for it: evicting
// it makes those waiters sit through a reload as well, which is the sawtooth - one
// decode, evict, reload, one decode, evict - this scheduler exists to avoid.
func TestFIFO_NoSwapWhileQueued(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	eff.states["b"] = process.StateStopped
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	s.OnRequest(req("a")) // fast path: a serves, inFlight[a]=1
	s.OnRequest(req("b")) // would evict busy a -> queued (b is ahead of a's second request)
	s.OnRequest(req("a")) // a second request for a -> queued behind b

	s.OnServeDone(ServeDoneEvent{ModelID: "a"}) // inFlight[a]=0, but a's own request is still waiting

	if got := eff.startsFor("b"); got != 0 {
		t.Fatalf("StartSwap(b)=%d want 0: a has a request waiting for it", got)
	}

	// With a served and nothing left waiting for it, b is free to take the slot.
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if got := eff.startsFor("b"); got != 1 {
		t.Fatalf("StartSwap(b)=%d want 1 once nothing is waiting for a", got)
	}
}

// TestFIFO_HoldsADecodeWhileAPrefillRuns covers the declared-intent rule: a prefill
// and a decode sharing the same slots finish slower together than one after the
// other, so an interactive request waits for the prefill to drain.
func TestFIFO_HoldsADecodeWhileAPrefillRuns(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)

	prefill := req("a")
	prefill.Intent = swaputil.IntentPrefill
	s.OnRequest(prefill)
	if got := eff.served("a"); got != 1 {
		t.Fatalf("served(a)=%d want 1: the prefill starts at once", got)
	}

	decode := req("a")
	decode.Intent = swaputil.IntentInteractive
	s.OnRequest(decode)
	if got := eff.served("a"); got != 1 {
		t.Fatalf("served(a)=%d want 1: the decode must wait for the prefill", got)
	}

	s.OnServeDone(ServeDoneEvent{ModelID: "a", Intent: swaputil.IntentPrefill})
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2: the decode starts once the prefill drained", got)
	}
}

// TestFIFO_APrefillIsNotHeldBehindADecode: only the decode waits. Holding both
// would deadlock the pair.
func TestFIFO_APrefillIsNotHeldBehindADecode(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)

	decode := req("a")
	decode.Intent = swaputil.IntentInteractive
	s.OnRequest(decode)

	prefill := req("a")
	prefill.Intent = swaputil.IntentPrefill
	s.OnRequest(prefill)
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2: a prefill does not wait for a decode", got)
	}
}

// TestFIFO_AnUndeclaredRequestIsNeverHeld keeps the feature opt-in: a client that
// sends no intent header behaves exactly as it did before this existed.
func TestFIFO_AnUndeclaredRequestIsNeverHeld(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)

	prefill := req("a")
	prefill.Intent = swaputil.IntentPrefill
	s.OnRequest(prefill)

	s.OnRequest(req("a")) // declares nothing
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2: a request that declares nothing is never held", got)
	}
}

// TestFIFO_BatchIsNotHeld: batch work is not a turn anybody is waiting on, so it
// takes the same route as an undeclared request.
func TestFIFO_BatchIsNotHeld(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)

	prefill := req("a")
	prefill.Intent = swaputil.IntentPrefill
	s.OnRequest(prefill)

	batch := req("a")
	batch.Intent = swaputil.IntentBatch
	s.OnRequest(batch)
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2: batch is not held", got)
	}
}

// TestFIFO_GrantServeFalseDoesNotLeakInFlight verifies that when a caller has
// walked away (GrantServe returns false) the in-flight count is not bumped, so a
// later evicting request is not blocked forever.
func TestFIFO_GrantServeFalseDoesNotLeakInFlight(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	eff.serveResult["a"] = false // a's waiter is gone by grant time
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	s.OnRequest(req("a"))
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"}) // grant fails, inFlight[a] stays 0

	// b evicts a; since a is not in-flight, b should start immediately.
	s.OnRequest(req("b"))
	if eff.startsFor("b") != 1 {
		t.Fatalf("StartSwap(b)=%d want 1 (no leaked in-flight on a)", eff.startsFor("b"))
	}
}

// TestFIFO_OnShutdown_FailsAllWaiters verifies shutdown errors every waiter the
// scheduler holds: active-swap waiters and queued requests alike.
func TestFIFO_OnShutdown_FailsAllWaiters(t *testing.T) {
	eff := newFakeEffects()
	for _, id := range []string{"a", "b", "c"} {
		eff.states[id] = process.StateStopped
	}
	// a and b load in parallel; c collides with both and queues.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"c": {"a", "b"}}}, eff)

	s.OnRequest(req("a")) // StartSwap(a)
	s.OnRequest(req("a")) // join a
	s.OnRequest(req("b")) // StartSwap(b)
	s.OnRequest(req("b")) // join b
	s.OnRequest(req("c")) // queued

	s.OnShutdown(errors.New("shutting down"))

	if got := eff.errored(""); got != 5 {
		t.Errorf("error grants=%d want 5 (2 a + 2 b + 1 c)", got)
	}
}

func TestFIFO_OnUnload_ReleasesActiveWaiters(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff)

	s.OnRequest(req("a")) // active swap a with one waiter
	s.OnRequest(req("a")) // join

	s.OnUnload([]string{"a"}, time.Second)

	if got := eff.errored("a"); got != 2 {
		t.Errorf("errored(a)=%d want 2 (active swap waiters released)", got)
	}
	if len(eff.stops) != 1 || len(eff.stops[0].ids) != 1 || eff.stops[0].ids[0] != "a" {
		t.Errorf("StopProcesses=%+v want one call stopping [a]", eff.stops)
	}
	if eff.stops[0].timeout != time.Second {
		t.Errorf("StopProcesses timeout=%v want 1s", eff.stops[0].timeout)
	}
}

func TestFIFO_OnUnload_DropsQueuedRequests(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	// b evicts a, so a request for b queues while a is loading.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	s.OnRequest(req("a")) // StartSwap(a)
	s.OnRequest(req("b")) // queued

	s.OnUnload([]string{"b"}, time.Second)

	if got := eff.errored("b"); got != 1 {
		t.Errorf("errored(b)=%d want 1 (queued request dropped)", got)
	}
	if got := eff.startsFor("b"); got != 0 {
		t.Errorf("StartSwap(b)=%d want 0 (b should never start)", got)
	}
	// a's swap is untouched: its waiter is neither served nor errored yet.
	if eff.served("a") != 0 || eff.errored("a") != 0 {
		t.Errorf("a swap should be untouched: served=%d errored=%d", eff.served("a"), eff.errored("a"))
	}
}

// TestFIFO_PriorityQueueOrder verifies queued requests are ordered by descending
// priority, with arrival (FIFO) order preserved among equal-priority models.
func TestFIFO_PriorityQueueOrder(t *testing.T) {
	eff := newFakeEffects()
	for _, m := range []string{"z", "A", "B", "C", "D"} {
		eff.states[m] = process.StateStopped
	}
	// z's swap evicts every other model, so any request that arrives while z is
	// loading collides with z's in-flight swap and parks in the queue.
	planner := &stubPlanner{evict: map[string][]string{"z": {"A", "B", "C", "D"}}}
	cfg := config.FifoConfig{Priority: map[string]int{"A": 10, "B": 5, "C": 5, "D": 1}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), planner, cfg, nil, eff)

	s.OnRequest(req("z")) // StartSwap(z, [A,B,C,D])

	// Arrive out of priority order; B before C exercises FIFO tie-breaking.
	for _, m := range []string{"B", "D", "C", "A"} {
		s.OnRequest(req(m))
	}

	got := make([]string, len(s.queued))
	for i, q := range s.queued {
		got[i] = q.Model
	}
	want := []string{"A", "B", "C", "D"}
	if len(got) != len(want) {
		t.Fatalf("queue=%v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("queue=%v want %v", got, want)
		}
	}
}

// TestFIFO_OnCancel_QueuedRequest verifies that cancelling a queued request
// prevents drainQueue from ever starting a model load for it. Without OnCancel
// the dead request would sit in the queue until a drain triggers a wasted swap.
func TestFIFO_OnCancel_QueuedRequest(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	// b evicts a, so a request for b queues while a is loading.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	s.OnRequest(req("a")) // StartSwap(a)

	cancelledReq := reqCh("b")
	s.OnRequest(cancelledReq) // queued (collides with a's in-flight swap)
	if len(s.queued) != 1 {
		t.Fatalf("queue len=%d want 1 before cancel", len(s.queued))
	}

	// Client disconnects.
	s.OnCancel(cancelledReq)

	if len(s.queued) != 0 {
		t.Fatalf("queue len=%d want 0 after cancel", len(s.queued))
	}

	// a's swap finishes; drainQueue runs but b is gone — no swap for b.
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})

	if got := eff.startsFor("b"); got != 0 {
		t.Errorf("StartSwap(b)=%d want 0 (cancelled request should not trigger a load)", got)
	}
}

// A completion or retry can reach the run loop before the cancellation notice.
// Neither should have to wait for OnCancel to free the disconnected caller's slot.
func TestFIFO_QueuedCancellationBeforeOnCancel(t *testing.T) {
	for _, event := range []string{"completion", "retry", "during planning"} {
		t.Run(event, func(t *testing.T) {
			eff := newFakeEffects()
			eff.states["a"] = process.StateReady
			eff.states["b"] = process.StateStopped
			planner := &stubPlanner{evict: map[string][]string{"b": {"a"}}}
			models := map[string]config.ModelConfig{"b": {ConcurrencyLimit: 1}}
			s := NewFIFO("test", logmon.NewWriter(io.Discard), planner, config.FifoConfig{}, models, eff)

			s.OnRequest(req("a"))
			waiting := reqCh("b")
			ctx, cancel := context.WithCancel(t.Context())
			waiting.Ctx = ctx
			s.OnRequest(waiting)
			assertAdmitted(t, waiting)
			if event == "during planning" {
				planner.onPlan = cancel
			} else {
				cancel()
			}

			if event != "retry" {
				s.OnServeDone(ServeDoneEvent{ModelID: "a"})
				planner.onPlan = nil
				if got := eff.startsFor("b"); got != 0 {
					t.Errorf("cancelled request started %d swaps for b", got)
				}
			}

			retry := reqCh("b")
			s.OnRequest(retry)
			assertAdmitted(t, retry)
			s.OnCancel(waiting)
			if event == "retry" {
				s.OnServeDone(ServeDoneEvent{ModelID: "a"})
			}
			s.OnSwapDone(SwapDone{ModelID: "b"})
			if eff.served("b") != 1 || eff.lastServeReq.Respond != retry.Respond {
				t.Fatal("only the retry should have received a handler")
			}
		})
	}
}

// TestFIFO_OnCancel_SwapWaiter verifies that cancelling a request that joined an
// in-flight swap removes it from the waiter list. When the swap completes, the
// cancelled waiter receives no grant and does not bump the in-flight count.
func TestFIFO_OnCancel_SwapWaiter(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff)

	liveReq := reqCh("a")
	cancelledReq := reqCh("a")
	s.OnRequest(liveReq)      // starts swap
	s.OnRequest(cancelledReq) // joins

	if sw := s.active["a"]; len(sw.waiters) != 2 {
		t.Fatalf("waiters=%d want 2", len(sw.waiters))
	}

	s.OnCancel(cancelledReq)

	if sw := s.active["a"]; len(sw.waiters) != 1 {
		t.Fatalf("waiters=%d want 1 after cancel", len(sw.waiters))
	}

	// Swap finishes: only the live waiter is granted.
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})

	if got := eff.served("a"); got != 1 {
		t.Errorf("served(a)=%d want 1 (only the non-cancelled waiter)", got)
	}
}

// TestFIFO_OnCancel_NotPresent is a no-op: cancelling a request that was already
// granted (and is no longer queued or waiting) must not affect anything.
func TestFIFO_OnCancel_NotPresent(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)

	r := reqCh("a")
	s.OnRequest(r) // fast-path served immediately

	// Cancel after grant — should be a harmless no-op.
	s.OnCancel(r)

	if got := eff.served("a"); got != 1 {
		t.Errorf("served(a)=%d want 1 (cancel of granted request is a no-op)", got)
	}
	if len(s.queued) != 0 {
		t.Errorf("queue should be empty, len=%d", len(s.queued))
	}
}

// newFIFOWithLimit builds a FIFO whose single model has the given concurrency
// limit, already in StateReady so every request exercises the fast path.
func newFIFOWithLimit(t *testing.T, model string, limit int) (*FIFO, *fakeEffects) {
	t.Helper()
	eff := newFakeEffects()
	eff.states[model] = process.StateReady
	models := map[string]config.ModelConfig{
		model: {ConcurrencyLimit: limit, ConcurrencyQueue: -1},
	}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)
	return s, eff
}

// TestFIFO_ConcurrencyLimit_RejectsOverLimit verifies that a request arriving
// while the model is at capacity gets rejected during admission, before it can
// be queued or served, and that a new request succeeds once capacity returns.
func TestFIFO_ConcurrencyLimit_RejectsOverLimit(t *testing.T) {
	s, eff := newFIFOWithLimit(t, "a", 1)

	// First request: served (inFlight 0 → 1).
	r1 := req("a")
	s.OnRequest(r1)
	assertAdmitted(t, r1)
	if got := eff.served("a"); got != 1 {
		t.Fatalf("served(a)=%d want 1", got)
	}

	// Second request while slot is occupied: rejected at admission with 429.
	r2 := req("a")
	s.OnRequest(r2)
	assertAdmission429(t, r2)
	if got := eff.errored("a"); got != 0 {
		t.Fatalf("errored(a)=%d want 0 (over-limit rejects before grant)", got)
	}

	// After the in-flight request finishes, a new request succeeds.
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	r3 := req("a")
	s.OnRequest(r3)
	assertAdmitted(t, r3)
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2 after drain", got)
	}
}

// TestFIFO_ConcurrencyLimit_DefaultIsTen verifies that a model without an
// explicit ConcurrencyLimit serves 10 at once, and the 11th waits in line
// (no 429) until one of them finishes.
func TestFIFO_ConcurrencyLimit_DefaultIsTen(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	// nil models → every model gets defaultConcurrencyLimit (10).
	s := newFIFO(&stubPlanner{}, eff)

	for i := 0; i < 10; i++ {
		r := req("a")
		s.OnRequest(r)
		assertAdmitted(t, r)
	}
	if got := eff.served("a"); got != 10 {
		t.Fatalf("served(a)=%d want 10 (default limit)", got)
	}

	r := req("a")
	s.OnRequest(r)
	assertAdmitted(t, r)
	if got := eff.served("a"); got != 10 {
		t.Fatalf("served(a)=%d want 10: the 11th waits", got)
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if got := eff.served("a"); got != 11 {
		t.Fatalf("served(a)=%d want 11 once a slot frees", got)
	}
}

// TestFIFO_ConcurrencyQueue_WaitsInOrderAndRefusesPastTheLine: over the limit a
// request waits; the line is served oldest first; only past the line is a 429.
func TestFIFO_ConcurrencyQueue_WaitsInOrderAndRefusesPastTheLine(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	models := map[string]config.ModelConfig{"a": {ConcurrencyLimit: 1, ConcurrencyQueue: 2}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)

	r1, r2, r3, r4 := req("a"), req("a"), req("a"), req("a")
	for _, r := range []HandlerReq{r1, r2, r3} {
		s.OnRequest(r)
		assertAdmitted(t, r)
	}
	s.OnRequest(r4)
	assertAdmission429(t, r4)
	if got := len(s.slotWait["a"]); got != 2 {
		t.Fatalf("line=%d want 2", got)
	}
	if st := s.Status(); len(st.Queued) != 2 {
		t.Fatalf("status shows %d waiting, want 2", len(st.Queued))
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if eff.served("a") != 2 || len(s.slotWait["a"]) != 1 || s.slotWait["a"][0].Respond != r3.Respond {
		t.Fatalf("after one finished: served=%d line=%d (r2 goes first)", eff.served("a"), len(s.slotWait["a"]))
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if eff.served("a") != 3 || len(s.slotWait) != 0 || len(s.reserved) != 0 {
		t.Fatalf("all served: served=%d line=%v reserved=%v", eff.served("a"), s.slotWait, s.reserved)
	}
}

// TestFIFO_ConcurrencyQueue_CancelLeavesTheLine: a client that gives up while
// waiting for a slot frees its place and its reservation.
func TestFIFO_ConcurrencyQueue_CancelLeavesTheLine(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	models := map[string]config.ModelConfig{"a": {ConcurrencyLimit: 1}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)
	r1, r2, r3 := req("a"), reqCh("a"), req("a")
	s.OnRequest(r1)
	s.OnRequest(r2)
	s.OnRequest(r3)
	s.OnCancel(r2)
	if len(s.slotWait["a"]) != 1 || s.reserved["a"] != 2 {
		t.Fatalf("after cancel: line=%d reserved=%d", len(s.slotWait["a"]), s.reserved["a"])
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if eff.served("a") != 2 {
		t.Fatalf("r3 is served next: served=%d", eff.served("a"))
	}
}

// TestFIFO_ConcurrencyQueue_SwapWaitersOverTheLimitWait: more callers than the
// limit join a load; once it is ready the extra ones wait for slots.
func TestFIFO_ConcurrencyQueue_SwapWaitersOverTheLimitWait(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	models := map[string]config.ModelConfig{"a": {ConcurrencyLimit: 2}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)
	rs := []HandlerReq{req("a"), req("a"), req("a"), req("a")}
	for _, r := range rs {
		s.OnRequest(r)
		assertAdmitted(t, r)
	}
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})
	if eff.served("a") != 2 || len(s.slotWait["a"]) != 2 {
		t.Fatalf("served=%d line=%d", eff.served("a"), len(s.slotWait["a"]))
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})
	if eff.served("a") != 4 {
		t.Fatalf("served=%d want 4", eff.served("a"))
	}
}

// TestFIFO_ConcurrencyQueue_UnloadFailsTheLine: unloading a model answers the
// requests waiting for its slots with the unload error.
func TestFIFO_ConcurrencyQueue_UnloadFailsTheLine(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	models := map[string]config.ModelConfig{"a": {ConcurrencyLimit: 1}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)
	s.OnRequest(req("a"))
	s.OnRequest(req("a"))
	s.OnUnload([]string{"a"}, time.Second)
	if eff.errored("a") != 1 || len(s.slotWait) != 0 {
		t.Fatalf("errored=%d line=%v", eff.errored("a"), s.slotWait)
	}
}

// TestFIFO_ConcurrencyQueue_WaitersKeepTheirModelLoaded: a model with requests
// in line is busy, so another model's load waits rather than unloading it.
func TestFIFO_ConcurrencyQueue_WaitersKeepTheirModelLoaded(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	eff.states["b"] = process.StateStopped
	models := map[string]config.ModelConfig{"a": {ConcurrencyLimit: 1}, "b": {}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{evict: map[string][]string{"b": {"a"}}}, config.FifoConfig{}, models, eff)
	s.OnRequest(req("a"))
	s.OnRequest(req("a"))
	s.OnRequest(req("b"))
	if eff.startsFor("b") != 0 {
		t.Fatalf("b must not unload a while requests wait for a")
	}
}

// TestFIFO_ConcurrencyLimit_CustomLimit verifies a ConcurrencyLimit greater
// than zero overrides the default.
func TestFIFO_ConcurrencyLimit_CustomLimit(t *testing.T) {
	s, eff := newFIFOWithLimit(t, "a", 2)

	r1 := req("a")
	r2 := req("a")
	r3 := req("a")
	s.OnRequest(r1)
	s.OnRequest(r2)
	s.OnRequest(r3)
	assertAdmitted(t, r1)
	assertAdmitted(t, r2)
	assertAdmission429(t, r3)

	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2 (custom limit)", got)
	}
	if got := eff.errored("a"); got != 0 {
		t.Fatalf("errored(a)=%d want 0 (over custom limit rejects before grant)", got)
	}
}

// TestFIFO_ConcurrencyLimit_SwapWaiters verifies that when more swap waiters
// exist than the concurrency limit, excess waiters are rejected during
// admission rather than after the loading stream has started.
func TestFIFO_ConcurrencyLimit_SwapWaiters(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	models := map[string]config.ModelConfig{
		"a": {ConcurrencyLimit: 2, ConcurrencyQueue: -1},
	}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)

	// Three requests arrive while model is loading: one starts swap, two join.
	r1 := req("a")
	r2 := req("a")
	r3 := req("a")
	s.OnRequest(r1)
	s.OnRequest(r2)
	s.OnRequest(r3)
	assertAdmitted(t, r1)
	assertAdmitted(t, r2)
	assertAdmission429(t, r3)

	if got := eff.startsFor("a"); got != 1 {
		t.Fatalf("StartSwap(a)=%d want 1", got)
	}
	if sw := s.active["a"]; len(sw.waiters) != 2 {
		t.Fatalf("waiters=%d want 2 (third request must not join)", len(sw.waiters))
	}

	// Swap completes: only the two admitted requests are served.
	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})

	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2", got)
	}
	if got := eff.errored("a"); got != 0 {
		t.Fatalf("errored(a)=%d want 0 (excess waiter rejected at admission)", got)
	}
}

func TestFIFO_ConcurrencyLimit_QueuedWaitersReserveCapacity(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	models := map[string]config.ModelConfig{
		"a": {ConcurrencyLimit: 2, ConcurrencyQueue: -1},
		"b": {},
	}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{evict: map[string][]string{"a": {"b"}}}, config.FifoConfig{}, models, eff)

	bReq := req("b")
	aReq1 := req("a")
	aReq2 := req("a")
	aReq3 := req("a")

	s.OnRequest(bReq)  // StartSwap(b)
	s.OnRequest(aReq1) // queued behind b
	s.OnRequest(aReq2) // queued behind b
	s.OnRequest(aReq3) // rejected before queueing

	assertAdmitted(t, bReq)
	assertAdmitted(t, aReq1)
	assertAdmitted(t, aReq2)
	assertAdmission429(t, aReq3)

	if got := len(s.queued); got != 2 {
		t.Fatalf("queue len=%d want 2", got)
	}
	if got := eff.startsFor("a"); got != 0 {
		t.Fatalf("StartSwap(a)=%d want 0 while b is loading", got)
	}

	eff.states["b"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "b"})
	s.OnServeDone(ServeDoneEvent{ModelID: "b"})
	if got := eff.startsFor("a"); got != 1 {
		t.Fatalf("StartSwap(a)=%d want 1 after b drains", got)
	}

	eff.states["a"] = process.StateReady
	s.OnSwapDone(SwapDone{ModelID: "a"})
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served(a)=%d want 2", got)
	}
}

func TestFIFO_ConcurrencyLimit_CancelledQueuedWaiterReleasesReservation(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	models := map[string]config.ModelConfig{
		"a": {ConcurrencyLimit: 1, ConcurrencyQueue: -1},
		"b": {},
	}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{evict: map[string][]string{"a": {"b"}}}, config.FifoConfig{}, models, eff)

	bReq := req("b")
	cancelledReq := reqCh("a")
	rejectedReq := req("a")
	retryReq := req("a")

	s.OnRequest(bReq)
	s.OnRequest(cancelledReq)
	s.OnRequest(rejectedReq)
	assertAdmitted(t, bReq)
	assertAdmitted(t, cancelledReq)
	assertAdmission429(t, rejectedReq)

	s.OnCancel(cancelledReq)
	s.OnRequest(retryReq)
	assertAdmitted(t, retryReq)

	if got := len(s.queued); got != 1 {
		t.Fatalf("queue len=%d want 1 after cancel and retry", got)
	}
}

// recordingPlanner is a Swapper that also implements UsageObserver.
type recordingPlanner struct {
	stubPlanner
	events []string
}

func (r *recordingPlanner) OnServeStart(id string) { r.events = append(r.events, "start:"+id) }
func (r *recordingPlanner) OnServeDone(id string)  { r.events = append(r.events, "done:"+id) }
func (r *recordingPlanner) OnSwapDone(id string, took time.Duration, err error) {
	ev := "swap:" + id
	if err != nil {
		ev += ":err"
	}
	if took < 0 {
		ev += ":negative"
	}
	r.events = append(r.events, ev)
}

func TestFIFO_UsageObserverSeesServeAndSwap(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	planner := &recordingPlanner{}
	s := newFIFO(planner, eff)

	r := req("a")
	s.OnRequest(r)
	assertAdmitted(t, r)
	s.OnSwapDone(SwapDone{ModelID: "a"})
	s.OnServeDone(ServeDoneEvent{ModelID: "a"})

	want := []string{"swap:a", "start:a", "done:a"}
	if len(planner.events) != len(want) {
		t.Fatalf("events=%v want %v", planner.events, want)
	}
	for i := range want {
		if planner.events[i] != want[i] {
			t.Fatalf("events=%v want %v", planner.events, want)
		}
	}
}

// A grant the caller never received must not count as a serve start.
func TestFIFO_UsageObserverSkipsFailedGrant(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	eff.serveResult["a"] = false
	planner := &recordingPlanner{}
	s := newFIFO(planner, eff)

	r := req("a")
	s.OnRequest(r)
	assertAdmitted(t, r)

	if len(planner.events) != 0 {
		t.Fatalf("events=%v want none", planner.events)
	}
}

func TestFIFO_StatusReportsQueueSwapsAndInFlight(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	eff.states["b"] = process.StateStopped
	// b can only run if a is evicted, so b queues behind a's swap.
	s := newFIFO(&stubPlanner{evict: map[string][]string{"b": {"a"}}}, eff)

	ra := req("a")
	s.OnRequest(ra)
	rb := req("b")
	rb.Arrived = time.Now().Add(-3 * time.Second)
	s.OnRequest(rb)

	st := s.Status()
	if len(st.Swaps) != 1 || st.Swaps[0].Model != "a" || st.Swaps[0].Waiters != 1 {
		t.Fatalf("swaps=%+v want one swap of a with one waiter", st.Swaps)
	}
	if len(st.Queued) != 1 || st.Queued[0].Model != "b" || st.Queued[0].Position != 1 {
		t.Fatalf("queued=%+v want b at position 1", st.Queued)
	}
	if st.Queued[0].Waited < 3*time.Second {
		t.Fatalf("waited=%v want at least 3s", st.Queued[0].Waited)
	}

	s.OnSwapDone(SwapDone{ModelID: "a"})
	st = s.Status()
	if st.InFlight["a"] != 1 || len(st.Swaps) != 0 {
		t.Fatalf("after swap: inFlight=%v swaps=%+v want a in flight and no swaps", st.InFlight, st.Swaps)
	}
}

// stayingPlanner reports some models as staying loaded (used moments ago).
type stayingPlanner struct {
	stubPlanner
	staying map[string]bool
}

func (s *stayingPlanner) StaysLoaded(model string) (bool, float64) { return s.staying[model], 42 }

func reqID(model, id string) HandlerReq {
	r := reqCh(model)
	r.Ctx = WithRequestID(context.Background(), id)
	return r
}

// A chat's model that just answered is not unloaded for another model: the
// other request waits, says why, and goes once the model's protect time runs
// out or a person sends it on.
func TestFIFO_AProtectedModelStaysForItsNextPrompt(t *testing.T) {
	notes := map[string]string{}
	Marks.SetNote(func(id, why string) { notes[id] = why })
	t.Cleanup(func() { Marks.SetNote(nil); Marks.Forget("7"); Marks.Forget("8") })

	eff := newFakeEffects()
	eff.states["coder"] = process.StateReady
	eff.states["small"] = process.StateStopped
	pl := &stayingPlanner{stubPlanner: stubPlanner{evict: map[string][]string{"small": {"coder"}}}, staying: map[string]bool{"coder": true}}
	s := newFIFO(pl, eff)

	s.OnRequest(reqID("small", "7"))
	assert.Equal(t, 0, eff.startsFor("small"), "the coder was used moments ago: it stays")
	assert.Contains(t, notes["7"], "stays loaded 42 s more")
	s.OnRequest(req("coder"))
	assert.Equal(t, 1, eff.served("coder"), "its own next prompt is served at once")

	s.OnServeDone(ServeDoneEvent{ModelID: "coder"})
	s.OnTick()
	assert.Equal(t, 0, eff.startsFor("small"), "still within its protect time")

	Marks.Force("7") // Go next
	s.OnTick()
	assert.Equal(t, 1, eff.startsFor("small"))
	assert.Equal(t, "", notes["7"], "the note goes once it starts")

	// held: waits even with the coder no longer protected, until released
	pl.staying["coder"] = false
	eff.states["small"] = process.StateStopped
	Marks.Hold("8")
	s2 := newFIFO(pl, eff)
	s2.OnRequest(reqID("small", "8"))
	assert.Equal(t, 1, eff.startsFor("small"), "held: no new swap")
	assert.Contains(t, notes["8"], "held")
	Marks.Release("8")
	s2.OnTick()
	assert.Equal(t, 2, eff.startsFor("small"))
}

// limitPlanner is a stayingPlanner whose hold has a limit (WaitLimit).
type limitPlanner struct {
	stayingPlanner
	limit time.Duration
}

func (l *limitPlanner) MaxWait() time.Duration { return l.limit }

// A model kept busy by its own chat does not hold another model's request for
// ever: once that request has waited its limit, the busy model finishes the
// prompt it is on, its newer prompts queue behind, and the other model loads.
func TestFIFO_ARequestThatWaitedItsLimitGoesNext(t *testing.T) {
	t.Cleanup(func() { Marks.Forget("9") })
	eff := newFakeEffects()
	eff.states["coder"] = process.StateReady
	eff.states["small"] = process.StateStopped
	pl := &limitPlanner{stayingPlanner: stayingPlanner{stubPlanner: stubPlanner{evict: map[string][]string{"small": {"coder"}}},
		staying: map[string]bool{"coder": true}}, limit: time.Second}
	s := newFIFO(pl, eff)

	s.OnRequest(req("coder"))
	assert.Equal(t, 1, eff.served("coder"))

	fresh := reqID("small", "9")
	s.OnRequest(fresh)
	assert.Equal(t, 0, eff.startsFor("small"), "within its limit: the coder stays for its next prompt")
	s.OnRequest(req("coder"))
	assert.Equal(t, 2, eff.served("coder"), "the coder's own prompt is served while the other request is within its limit")

	s.queued[0].Arrived = time.Now().Add(-2 * time.Second) // it has now waited past its limit
	later := req("coder")
	later.Arrived = time.Now()
	s.OnRequest(later)
	assert.Equal(t, 2, eff.served("coder"), "a newer prompt for the coder queues behind it")
	assert.Equal(t, 0, eff.startsFor("small"), "the coder is still answering: not unloaded mid-request")

	s.OnServeDone(ServeDoneEvent{ModelID: "coder"})
	s.OnServeDone(ServeDoneEvent{ModelID: "coder"})
	assert.Equal(t, 1, eff.startsFor("small"), "the coder finished: the waiting model loads, ahead of the newer coder prompt")
	assert.Equal(t, 2, eff.served("coder"))
}

// TestFIFO_ConcurrencyQueue_TakesTurnsBetweenApps: an app that queued many
// requests does not keep another app waiting behind all of them.
func TestFIFO_ConcurrencyQueue_TakesTurnsBetweenApps(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	models := map[string]config.ModelConfig{"a": {ConcurrencyLimit: 1}}
	s := NewFIFO("test", logmon.NewWriter(io.Discard), &stubPlanner{}, config.FifoConfig{}, models, eff)
	mk := func(client string) HandlerReq { r := reqCh("a"); r.Client = client; return r }
	first := mk("agent")
	s.OnRequest(first) // served
	burst := []HandlerReq{mk("agent"), mk("agent"), mk("agent")}
	for _, r := range burst {
		s.OnRequest(r)
	}
	hermes := mk("hermes")
	s.OnRequest(hermes) // came last
	s.OnServeDone(ServeDoneEvent{ModelID: "a", Client: "agent"})
	// the free slot goes to hermes: it has nothing running, the agent had one
	if len(s.slotWait["a"]) != 3 || s.slotWait["a"][0].Respond != burst[0].Respond {
		t.Fatalf("hermes should have been served next; line now %d long", len(s.slotWait["a"]))
	}
	for _, q := range s.slotWait["a"] {
		if q.Respond == hermes.Respond {
			t.Fatal("hermes is still waiting behind the agent's burst")
		}
	}
	if s.running["a"]["hermes"] != 1 {
		t.Fatalf("running %v", s.running["a"])
	}
}

// retryPlanner is a stubPlanner that has another machine for the model once.
type retryPlanner struct {
	stubPlanner
	left int
}

func (r *retryPlanner) RetryElsewhere(string) bool {
	if r.left > 0 {
		r.left--
		return true
	}
	return false
}

func TestFIFO_SwapDoneError_RetriesOnAnotherMachine(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&retryPlanner{left: 1}, eff)

	s.OnRequest(req("a"))
	s.OnRequest(req("a"))
	s.OnSwapDone(SwapDone{ModelID: "a", Err: errors.New("out of memory")})

	if eff.errored("a") != 0 {
		t.Fatalf("errored(a)=%d want 0: the planner had another machine", eff.errored("a"))
	}
	if eff.startsFor("a") != 2 {
		t.Fatalf("startsFor(a)=%d want 2: one retry load", eff.startsFor("a"))
	}

	s.OnSwapDone(SwapDone{ModelID: "a", Err: errors.New("out of memory")})
	if eff.errored("a") != 2 {
		t.Errorf("errored(a)=%d want 2: no machine left", eff.errored("a"))
	}
}

func TestFIFO_ReadyModelUnloadsNothing(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	eff.states["b"] = process.StateReady
	s := newFIFO(&stubPlanner{evict: map[string][]string{"a": {"b"}}, ready: true}, eff)
	s.OnRequest(req("a"))
	if eff.served("a") != 1 || eff.startsFor("a") != 0 {
		t.Fatalf("a is up: served=%d swaps=%d", eff.served("a"), eff.startsFor("a"))
	}
}

func TestFIFO_PrefillHoldSurvivesATick(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateReady
	s := newFIFO(&stubPlanner{}, eff)
	prefill, decode := req("a"), req("a")
	prefill.Intent, decode.Intent = swaputil.IntentPrefill, swaputil.IntentInteractive
	s.OnRequest(prefill)
	s.OnRequest(decode)
	s.OnTick()
	if got := eff.served("a"); got != 1 {
		t.Fatalf("served %d, the decode should wait for the prefill", got)
	}
	s.OnServeDone(ServeDoneEvent{ModelID: "a", Intent: swaputil.IntentPrefill})
	if got := eff.served("a"); got != 2 {
		t.Fatalf("served %d, the decode should go once the prefill is done", got)
	}
}

// A load that an unload cancelled reports its end late; a new load of the same
// model must not take that for its own.
func TestFIFO_LateSwapDoneOfAnUnloadedModel(t *testing.T) {
	eff := newFakeEffects()
	eff.states["a"] = process.StateStopped
	s := newFIFO(&stubPlanner{}, eff)
	s.OnRequest(req("a"))
	s.OnUnload([]string{"a"}, time.Second)
	s.OnRequest(req("a"))
	before := len(eff.grants)
	s.OnSwapDone(SwapDone{ModelID: "a", Err: errors.New("start aborted")})
	if len(eff.grants) != before {
		t.Fatal("the new request got the old load's error")
	}
	s.OnSwapDone(SwapDone{ModelID: "a"})
	if eff.served("a") != 1 {
		t.Fatal("the new request was not served")
	}
}
