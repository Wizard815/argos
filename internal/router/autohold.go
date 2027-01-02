package router

import (
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/config"
)

// Auto mode (config.AutoHoldConfig). A busy model counts as kept, like one a
// schedule rule keeps, so everything that treats a kept model (waiting, Go
// next, failover, eviction order) treats it the same. A quiet one is unloaded
// for another request after a short idle time, with its chats saved.

// maxQuiet is the longest a quiet model's idle time grows with its load time.
const maxQuiet = 5 * time.Minute

// autoHits carries each model's recent requests across config reloads.
var autoHits = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

type autoHold struct {
	on          bool
	hotRequests int
	hotWindow   time.Duration
	idle        time.Duration
	giveUp      time.Duration
	canSave     map[string]bool // models with --slot-save-path
	hits        map[string][]time.Time
}

func (p *poolSwapper) initAutoHold(conf config.Config, c config.AutoHoldConfig) {
	a := autoHold{
		on:          c.Enabled,
		hotRequests: c.HotRequests,
		hotWindow:   time.Duration(c.HotMinutes) * time.Minute,
		idle:        60 * time.Second,
		giveUp:      300 * time.Second,
		canSave:     map[string]bool{},
		hits:        map[string][]time.Time{},
	}
	if a.hotRequests == 0 {
		a.hotRequests = 5
	}
	if a.hotWindow == 0 {
		a.hotWindow = 10 * time.Minute
	}
	if c.IdleSeconds != nil {
		a.idle = time.Duration(*c.IdleSeconds) * time.Second
	}
	if c.GiveUpSeconds != nil {
		a.giveUp = time.Duration(*c.GiveUpSeconds) * time.Second
	}
	if a.on {
		for id, mc := range conf.Models {
			a.canSave[id] = strings.Contains(mc.Cmd, "--slot-save-path")
		}
		autoHits.Lock()
		for id, hits := range autoHits.m {
			a.hits[id] = append([]time.Time(nil), hits...)
		}
		autoHits.Unlock()
	}
	p.auto = a
}

// countHit records a request for model. Called with p.mu held.
func (p *poolSwapper) countHit(model string) {
	now := p.now()
	hits := append(p.auto.hits[model], now)
	// only as many as it takes to be busy are worth remembering
	for len(hits) > p.auto.hotRequests || (len(hits) > 0 && now.Sub(hits[0]) >= p.auto.hotWindow) {
		hits = hits[1:]
	}
	p.auto.hits[model] = hits
	autoHits.Lock()
	autoHits.m[model] = append([]time.Time(nil), hits...)
	autoHits.Unlock()
}

// hot reports whether auto mode holds model. Called with p.mu held.
func (p *poolSwapper) hot(model string) bool {
	hits := p.auto.hits[model]
	return p.auto.on && len(hits) >= p.auto.hotRequests && p.now().Sub(hits[len(hits)-p.auto.hotRequests]) < p.auto.hotWindow
}

// quiet is how long model stays loaded after its last request in auto mode:
// long enough that swapping it out between two turns of a chat does not cost
// more than it saves. Called with p.mu held.
func (p *poolSwapper) quiet(model string) time.Duration {
	return max(p.auto.idle, min(2*p.reloadCost(model), maxQuiet))
}

// GiveUp implements scheduler.GiveUpLimit.
func (p *poolSwapper) GiveUp() time.Duration {
	if !p.auto.on {
		return 0
	}
	return p.auto.giveUp
}
