package server

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/router"
)

// Dip guard (routing.router.settings.pool.dipGuard).
//
// A model started with --parallel 4 has room for four chats, and VRAM says
// nothing more about it: the KV cache is set aside when it loads. But four
// chats share one GPU's compute, so each answers slower than one alone, and
// how much slower depends on the model and the card. On some a second chat
// costs each 10%; on others four chats each run at a quarter of the speed,
// and nobody gets a usable answer.
//
// So Argos compares speeds. Each slot's answer speed is in the model's log
// (tg_3s, per slot, so per chat), and the share watch already knows the
// model's speed alone. A new chat for a model that is answering others waits
// while:
//
//   - the chats it has now answer at under keep of the speed alone (the dip
//     is here already), or
//   - the model was seen, with one more chat than it has now, to answer each
//     at under keep (the dip it would cause).
//
// It goes as soon as a chat finishes and the speeds come back, after the
// longest wait, or when sent on by hand (Go next). The first MinChats chats
// never wait, and a model whose speed alone is not known yet holds nothing.

const dipFresh = 6 * time.Second // a slot speed older than this is not "now"

type dipGuardState struct {
	mu      sync.Mutex
	chats   map[string]int          // requests let into each model, not finished yet
	waiting map[string][]*dipTicket // in arrival order, per model
	slots   func(model string) []router.Slot
	solo    func(model string) (float64, bool)
	crowdAt func(model string, chats int) (router.Crowd, bool)
	now     func() time.Time
	poll    time.Duration
}

type dipTicket struct{ id string }

func newDipGuard() *dipGuardState {
	return &dipGuardState{
		chats: map[string]int{}, waiting: map[string][]*dipTicket{},
		slots: router.Prefills.Slots, solo: router.Sharing.Solo, crowdAt: router.Sharing.CrowdAt,
		now: time.Now, poll: answerFirstPoll,
	}
}

// reason says why a new chat for model must wait now, or "". Called with
// d.mu held.
func (d *dipGuardState) reason(model string, cfg config.DipGuardConfig) string {
	n := d.chats[model]
	if n < cfg.Min() {
		return ""
	}
	solo, ok := d.solo(model)
	if !ok || solo <= 0 {
		return "" // its speed alone is not known: nothing to compare with
	}
	keep := cfg.Keep()
	var sum float64
	live := 0
	now := d.now()
	for _, sl := range d.slots(model) {
		if sl.Phase == router.PhaseGenerating && sl.GenTokensPerSecond > 0 && now.Sub(sl.Updated) <= dipFresh {
			sum += sl.GenTokensPerSecond
			live++
		}
	}
	if live > 0 {
		if r := sum / float64(live) / solo; r < keep {
			return fmt.Sprintf("dip guard: its %d chat(s) answer at %.0f%% of its speed alone (%.1f of %.1f t/s), under the %.0f%% it keeps",
				live, r*100, sum/float64(live), solo, keep*100)
		}
	}
	if c, ok := d.crowdAt(model, n+1); ok && c.Ratio < keep {
		return fmt.Sprintf("dip guard: with %d chats at once each answered at %.0f%% of its speed alone, under the %.0f%% it keeps; waits for one of the %d to finish",
			n+1, c.Ratio*100, keep*100, n)
	}
	return ""
}

// enter lets a new chat into model, waiting while the dip guard holds it.
// The chat counts until leave. False when the client gave up first.
func (s *Server) dipEnter(ctx context.Context, model, id string, cfg config.DipGuardConfig, setHeld func(string)) bool {
	d := s.dip
	d.mu.Lock()
	why := ""
	if len(d.waiting[model]) == 0 {
		why = d.reason(model, cfg)
	}
	if why == "" {
		d.chats[model]++
		d.mu.Unlock()
		return true
	}
	t := &dipTicket{id: id}
	d.waiting[model] = append(d.waiting[model], t)
	d.mu.Unlock()
	setHeld(why)

	skip, done := s.gate.holdUntil(id)
	defer done()
	start := time.Now()
	deadline := start.Add(cfg.Wait())
	tick := time.NewTicker(d.poll)
	defer tick.Stop()
	how := "the speeds came back"
	for {
		select {
		case <-ctx.Done():
			d.drop(model, t, false)
			setHeld("")
			return false
		case <-skip:
			how = "it was sent on by hand"
			d.drop(model, t, true)
		case <-s.shutdownCtx.Done():
			how = "Argos reloaded"
			d.drop(model, t, true)
		case <-tick.C:
			if time.Now().After(deadline) {
				how = "it waited the longest wait"
				d.drop(model, t, true)
				break
			}
			d.mu.Lock()
			first := len(d.waiting[model]) > 0 && d.waiting[model][0] == t
			why := ""
			if first {
				why = d.reason(model, cfg)
			}
			if first && why == "" {
				d.removeLocked(model, t)
				d.chats[model]++
				d.mu.Unlock()
				break
			}
			d.mu.Unlock()
			if why != "" {
				setHeld(why)
			}
			continue
		}
		break
	}
	setHeld("")
	s.proxylog.Infof("<%s> dip guard: held a chat for %s until %s", model, time.Since(start).Round(100*time.Millisecond), how)
	return true
}

// drop takes a ticket out of the line; in counts the chat as let in.
func (d *dipGuardState) drop(model string, t *dipTicket, in bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.removeLocked(model, t)
	if in {
		d.chats[model]++
	}
}

func (d *dipGuardState) removeLocked(model string, t *dipTicket) {
	q := d.waiting[model]
	for i, x := range q {
		if x == t {
			q = append(q[:i:i], q[i+1:]...)
			break
		}
	}
	if len(q) == 0 {
		delete(d.waiting, model)
	} else {
		d.waiting[model] = q
	}
}

// dipLeave ends a chat let in by dipEnter.
func (s *Server) dipLeave(model string) {
	d := s.dip
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.chats[model]--; d.chats[model] <= 0 {
		delete(d.chats, model)
	}
}

// dipApplies reports whether the dip guard covers a model: on, and the model
// answers several chats at once (one at a time has its own line).
func (s *Server) dipApplies(model string) bool {
	pool := s.cfg.Routing.Router.Settings.Pool
	if s.dip == nil || !pool.DipGuard.On() || pool.OneAtATimeFor(model) {
		return false
	}
	mc, ok := s.cfg.Models[model]
	return ok && parallelFromCmd(mc.Cmd) >= 2
}
