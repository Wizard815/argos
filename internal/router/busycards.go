package router

import (
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/gpumem"
	"github.com/Wizard815/Argos/internal/process"
)

// The busy guard. VRAM tells the pool whether a model fits on a card, not
// whether the card has compute to spare: another app (a game, ComfyUI, a
// llama-server Argos did not start) can hold 200 MB and keep the card 100%
// busy, and a model placed there runs at a fraction of its speed. So the
// pool reads each card's compute use too, and a card that something else
// keeps busy goes last when the pool picks cards for a model. It still gets
// the model when no other card has room: slow beats not at all.
//
// Only readings taken while none of Argos's own models on the card is
// answering, loading or just finished count, because those are Argos's work,
// not someone else's. The lowest of the last few such readings is what
// counts, so a spike does not mark a card busy: it has to stay busy for
// about busySamples*outsideEvery (20 s).

const (
	busySamples = 4                // the lowest of these readings counts
	busySettle  = 10 * time.Second // readings this soon after Argos's own work on the card are skipped
	busyStale   = time.Minute      // a card not read cleanly for this long is not counted busy
)

// readCardBusy reads live compute use per card (0-100 %). A var for tests.
var readCardBusy = cardBusy

var (
	cardBusyMu   sync.RWMutex
	cardBusyFrom func() map[string]float64
)

// SetCardBusySource gives the pool a live compute reading per card (0-100 %,
// keyed by card id), tried before rocm-smi, nvidia-smi and sysfs.
func SetCardBusySource(f func() map[string]float64) {
	cardBusyMu.Lock()
	cardBusyFrom = f
	cardBusyMu.Unlock()
}

func cardBusy() map[string]float64 {
	cardBusyMu.RLock()
	f := cardBusyFrom
	cardBusyMu.RUnlock()
	if f != nil {
		if busy := f(); len(busy) > 0 {
			return busy
		}
	}
	return gpumem.Busy()
}

// sampleBusy records one reading of compute use per card.
func (p *poolSwapper) sampleBusy(live map[string]float64, running map[string]process.ProcessState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.busyGuard || len(p.cards) == 0 || len(live) == 0 {
		return
	}
	now := p.now()
	for _, c := range p.allCards() {
		v, ok := live[c.id]
		if !ok {
			continue
		}
		p.busyLive[c.id] = v
		if p.argosWorksOn(c, running, now) {
			continue
		}
		h := append(p.busyHist[c.id], v)
		if len(h) > busySamples {
			h = h[len(h)-busySamples:]
		}
		p.busyHist[c.id] = h
		p.busyAt[c.id] = now
	}
}

// argosWorksOn reports whether one of Argos's models on card c is answering,
// loading or stopping, or answered within busySettle. Called with p.mu held.
func (p *poolSwapper) argosWorksOn(c poolCard, running map[string]process.ProcessState, now time.Time) bool {
	for id, state := range running {
		if p.usage(id, c) <= 0 {
			continue
		}
		if p.busy[id] > 0 || state != process.StateReady {
			return true
		}
		if t, ok := p.lastUsed[id]; ok && now.Sub(t) < busySettle {
			return true
		}
	}
	return false
}

// otherBusy is how busy card c is with work that is not Argos's (0-100 %):
// the lowest of its last busySamples clean readings, or 0 when there are not
// enough recent ones. Called with p.mu held.
func (p *poolSwapper) otherBusy(c poolCard) float64 {
	h := p.busyHist[c.id]
	if len(h) < busySamples || p.now().Sub(p.busyAt[c.id]) > busyStale {
		return 0
	}
	low := h[0]
	for _, v := range h[1:] {
		low = min(low, v)
	}
	return low
}

// hotCards is the cards that other work keeps busy past the guard's
// threshold. nil when the guard is off. Called with p.mu held.
func (p *poolSwapper) hotCards(all []poolCard) map[string]bool {
	if !p.busyGuard {
		return nil
	}
	var hot map[string]bool
	for _, c := range all {
		if p.otherBusy(c) >= p.busyMin {
			if hot == nil {
				hot = map[string]bool{}
			}
			hot[c.id] = true
		}
	}
	return hot
}
