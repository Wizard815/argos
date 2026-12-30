package router

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router/scheduler"
)

// Schedule rules (config.ScheduleRule). A model that served a request matching
// a keep rule is not unloaded for a request that matches none: that request
// loads elsewhere when a GPU has room (fits tries every machine in the model's
// list before anything is evicted), and otherwise waits until the kept model
// falls idle, or a person presses Go next. A rule with hours holds matching
// requests that would have to load a model outside them. A rule with
// saveContext has the model's chats saved when it is swapped out.

var (
	_ scheduler.Keeper         = (*poolSwapper)(nil)
	_ scheduler.HoursGate      = (*poolSwapper)(nil)
	_ scheduler.ClientObserver = (*poolSwapper)(nil)
	_ WaitGuard                = (*Pool)(nil)
)

// ruleUse is what the rules made of a model's recent requests.
type ruleUse struct {
	busy  int           // requests in flight that matched a keep rule
	keep  time.Duration // how long it is kept after the last of them
	until time.Time
	save  bool // save its chats when it is swapped out
}

// ruleUses carries ruleUse across config reloads, which build a new pool: a
// settings save must not drop a model that is being kept.
var ruleUses = struct {
	sync.Mutex
	m map[string]ruleUse
}{m: map[string]ruleUse{}}

func (p *poolSwapper) initRules(pc config.PoolConfig) {
	p.rules = pc.Rules
	p.timezone = pc.Timezone
	p.uses = map[string]ruleUse{}
	if len(p.rules) == 0 {
		return
	}
	ruleUses.Lock()
	defer ruleUses.Unlock()
	for id, u := range ruleUses.m {
		// only what a rule still asks for: a rule that was removed or changed
		// must not keep a model or save its chats until Argos restarts
		var keep time.Duration
		save := false
		for _, r := range p.rules {
			if len(r.Models) == 0 || slices.Contains(r.Models, id) {
				keep = max(keep, time.Duration(r.KeepMinutes)*time.Minute)
				save = save || r.SaveContext
			}
		}
		u.busy = 0
		u.save = u.save && save
		if u.keep > keep {
			if !u.until.IsZero() {
				u.until = u.until.Add(keep - u.keep)
			}
			u.keep = keep
		}
		p.uses[id] = u
		ruleUses.m[id] = u
	}
}

// matched is what the rules give a request: how long its model is kept, and
// whether its chats are saved on a swap.
func (p *poolSwapper) matched(model, client string) (keep time.Duration, save bool) {
	for _, r := range p.rules {
		if r.Matches(model, client) {
			keep = max(keep, time.Duration(r.KeepMinutes)*time.Minute)
			save = save || r.SaveContext
		}
	}
	return keep, save
}

// use records a matching request starting (delta 1) or finishing (-1).
func (p *poolSwapper) use(model, client string, delta int, count bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.auto.on && count {
		p.countHit(model)
	}
	keep, save := p.matched(model, client)
	if keep == 0 && !save {
		return
	}
	u := p.uses[model]
	u.save = u.save || save
	if keep > 0 {
		u.busy = max(u.busy+delta, 0)
		u.keep = max(u.keep, keep)
		u.until = p.now().Add(keep)
	}
	p.uses[model] = u
	ruleUses.Lock()
	ruleUses.m[model] = u
	ruleUses.Unlock()
}

// OnClientStart and OnClientDone implement scheduler.ClientObserver.
func (p *poolSwapper) OnClientStart(model, client string, low bool) { p.use(model, client, 1, !low) }
func (p *poolSwapper) OnClientDone(model, client string)            { p.use(model, client, -1, false) }

// inUse reports whether a rule keeps model now, or auto mode holds it as busy.
// Called with p.mu held.
func (p *poolSwapper) inUse(model string) bool {
	if p.hot(model) {
		return true
	}
	u, ok := p.uses[model]
	return ok && u.keep > 0 && (u.busy > 0 || p.now().Before(u.until))
}

// savesOnSwap reports whether a rule wants model's chats saved.
func (p *poolSwapper) savesOnSwap(model string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.uses[model].save || p.auto.canSave[model]
}

// KeptFrom implements scheduler.Keeper: the models in evict that a request for
// target from client may not unload. A request that a keep rule covers itself
// is not held.
func (p *poolSwapper) KeptFrom(target, client string, evict []string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.keptFromLocked(target, client, evict)
}

func (p *poolSwapper) keptFromLocked(target, client string, evict []string) []string {
	if keep, _ := p.matched(target, client); keep > 0 {
		return nil
	}
	var out []string
	for _, id := range evict {
		if p.inUse(id) {
			out = append(out, id)
		}
	}
	return out
}

// HoursHold implements scheduler.HoursGate: why a request that would have to
// load model waits for a rule's hours, or "".
func (p *poolSwapper) HoursHold(model, client string, low bool) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, r := range p.rules {
		if (low || !r.LowPriorityOnly) && r.Matches(model, client) && !r.Open(p.now(), p.timezone) {
			name := r.Name
			if name == "" {
				name = "a schedule rule"
			}
			return "waits for " + name + ": " + model + " is not loaded, and this work loads models only from " + r.From + " to " + r.To + " (Go next loads it now)"
		}
	}
	return ""
}

// WaitGuard is a router that can say a request would wait for a rule.
type WaitGuard interface {
	WouldWait(model, client string, low bool) bool
}

// WouldWait implements WaitGuard.
func (r *Pool) WouldWait(model, client string, low bool) bool {
	running := r.RunningModels()
	if _, up := running[model]; up {
		return false
	}
	p := r.swapper
	if p.HoursHold(model, client, low) != "" {
		return true
	}
	ids := make([]string, 0, len(running))
	for id := range running {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.keptFromLocked(model, client, p.evictionForLocked(model, ids))) > 0
}

// The evict hook runs before a model whose chats a rule saves is stopped to
// make room for another.
var evictHook atomic.Pointer[func(id, proxy, cmd string)]

// SetEvictHook installs the hook (nil removes it).
func SetEvictHook(fn func(id, proxy, cmd string)) {
	if fn == nil {
		evictHook.Store(nil)
		return
	}
	evictHook.Store(&fn)
}

func (b *baseRouter) beforeEvict(id string) {
	fn := evictHook.Load()
	if fn == nil || b.savesOnSwap == nil || !b.savesOnSwap(id) {
		return
	}
	if st, ok := b.ModelState(id); !ok || st != process.StateReady {
		return
	}
	mc := b.config.Models[id]
	(*fn)(id, mc.Proxy, mc.Cmd)
}
