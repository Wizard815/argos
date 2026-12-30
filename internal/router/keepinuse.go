package router

import (
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router/scheduler"
)

// Keep in use: a listed model that was used within keepInUse.idleMinutes is
// not unloaded for a model outside the list. The request for that model loads
// elsewhere when a GPU has room (fits tries every machine in its list before
// anything is evicted), and otherwise waits until the listed model falls idle,
// or a person presses Go next. Night only: see config.NightOnlyConfig.

var (
	_ scheduler.Keeper    = (*poolSwapper)(nil)
	_ scheduler.NightGate = (*poolSwapper)(nil)
	_ InUseGuard          = (*Pool)(nil)
)

// lastKept carries the listed models' last use across config reloads, which
// build a new pool: a settings save mid-game must not drop the protection.
var lastKept = struct {
	sync.Mutex
	at map[string]time.Time
}{at: map[string]time.Time{}}

func (p *poolSwapper) initKeep(pc config.PoolConfig) {
	p.keep = make(map[string]bool, len(pc.KeepInUse.Models))
	p.keepIdle = pc.KeepInUse.Idle()
	p.night = pc.NightOnly
	lastKept.Lock()
	defer lastKept.Unlock()
	for _, id := range pc.KeepInUse.Models {
		p.keep[id] = true
		if t, ok := lastKept.at[id]; ok {
			p.lastUsed[id] = t
		}
	}
}

// carryUse records a listed model's use. Called with p.mu held.
func (p *poolSwapper) carryUse(id string) {
	if !p.keep[id] {
		return
	}
	lastKept.Lock()
	lastKept.at[id] = p.lastUsed[id]
	lastKept.Unlock()
}

// inUse reports whether id is listed and busy or used lately. Called with p.mu
// held.
func (p *poolSwapper) inUse(id string) bool {
	if !p.keep[id] {
		return false
	}
	if p.busy[id] > 0 {
		return true
	}
	t, ok := p.lastUsed[id]
	return ok && p.now().Sub(t) < p.keepIdle
}

// KeptFrom implements scheduler.Keeper: the models in evict that a request for
// target may not unload.
func (p *poolSwapper) KeptFrom(target string, evict []string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.keptFromLocked(target, evict)
}

func (p *poolSwapper) keptFromLocked(target string, evict []string) []string {
	if p.keep[target] {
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

// NightHold implements scheduler.NightGate: why a request that would have to
// load model waits for the night, or "".
func (p *poolSwapper) NightHold(model, client string, low bool) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	listed := slices.Contains(p.night.Models, model) || (low && nightApp(p.night.Apps, client))
	if !listed || p.night.Open(p.now()) {
		return ""
	}
	return "waits for the night: " + model + " is not loaded, and this work loads models only from " + p.night.From + " to " + p.night.To + " (Go next loads it now)"
}

// nightApp reports whether client (ClientOf: "key:NAME|APP" or "ip:..|APP")
// is one of apps, by key name or app name.
func nightApp(apps []string, client string) bool {
	head, app, _ := strings.Cut(client, "|")
	key, isKey := strings.CutPrefix(head, "key:")
	for _, a := range apps {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		if strings.EqualFold(a, app) || (isKey && strings.EqualFold(a, key)) {
			return true
		}
	}
	return false
}

// InUseGuard is a router that can say a model would have to wait for one that
// is kept in use.
type InUseGuard interface {
	WaitsForInUse(model string) bool
}

// WaitsForInUse implements InUseGuard.
func (r *Pool) WaitsForInUse(model string) bool {
	running := r.RunningModels()
	if _, up := running[model]; up {
		return false
	}
	ids := make([]string, 0, len(running))
	for id := range running {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	p := r.swapper
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.keptFromLocked(model, p.evictionForLocked(model, ids))) > 0
}

// The evict hook runs before a kept model is stopped to make room for another
// (the server saves its chats there).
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
	k := b.config.Routing.Router.Settings.Pool.KeepInUse
	if fn == nil || !k.Saves() || !slices.Contains(k.Models, id) {
		return
	}
	if st, ok := b.ModelState(id); !ok || st != process.StateReady {
		return
	}
	mc := b.config.Models[id]
	(*fn)(id, mc.Proxy, mc.Cmd)
}
