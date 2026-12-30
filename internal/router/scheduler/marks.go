package scheduler

import (
	"context"
	"sync"
	"time"
)

// What a person did to a request from Schedule -> Live, and what the queue
// tells them about one. A request is known here by the id the engine's
// in-flight list gives it, carried on its context.
//
// Held: it waits in the queue and never makes a running model unload; it is
// still served at once by a model that is loaded and has room. Sent on ("go
// next"): it may unload a model that is only staying loaded because it was
// used a moment ago.

type requestIDKey struct{}

// WithRequestID tags a request's context with its in-flight id.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID is the in-flight id a request's context carries, or "".
func RequestID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

type marks struct {
	mu     sync.Mutex
	held   map[string]bool
	forced map[string]bool // a person pressed Go next
	urged  map[string]bool // the app asked for high priority
	low    map[string]bool // the app asked for low priority
	note   func(id, why string)
}

// Marks is the engine's: one per process, shared by every router so a hold
// survives a config reload.
var Marks = &marks{held: map[string]bool{}, forced: map[string]bool{}, urged: map[string]bool{}, low: map[string]bool{}}

// SetNote gives the queue a way to say why a request waits (the in-flight
// list's "held" text); "" clears it.
func (m *marks) SetNote(f func(id, why string)) {
	m.mu.Lock()
	m.note = f
	m.mu.Unlock()
}

func (m *marks) say(id, why string) {
	m.mu.Lock()
	f := m.note
	m.mu.Unlock()
	if f != nil && id != "" {
		f(id, why)
	}
}

// Hold keeps a request from making any model unload until Release.
func (m *marks) Hold(id string) {
	m.mu.Lock()
	m.held[id] = true
	delete(m.forced, id)
	m.mu.Unlock()
}

// Release lets a held request go on as it would have.
func (m *marks) Release(id string) {
	m.mu.Lock()
	delete(m.held, id)
	m.mu.Unlock()
}

// Force lets a request unload a model that is only staying loaded because it
// was used a moment ago (and releases a hold).
func (m *marks) Force(id string) {
	m.mu.Lock()
	delete(m.held, id)
	m.forced[id] = true
	m.mu.Unlock()
}

// Urge is an app's high priority: it does not wait for a model that is only
// staying loaded, but never unloads one kept in use, as Force does.
func (m *marks) Urge(id string) {
	m.mu.Lock()
	m.urged[id] = true
	m.mu.Unlock()
}

func (m *marks) Urged(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.urged[id]
}

// HoldLow is an app's low priority: a hold that a rule with hours can tell apart.
func (m *marks) HoldLow(id string) {
	m.Hold(id)
	m.mu.Lock()
	m.low[id] = true
	m.mu.Unlock()
}

func (m *marks) Low(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.low[id]
}

func (m *marks) Held(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.held[id]
}

func (m *marks) Forced(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.forced[id]
}

// Forget drops a finished request's marks.
func (m *marks) Forget(id string) {
	m.mu.Lock()
	delete(m.held, id)
	delete(m.forced, id)
	delete(m.urged, id)
	delete(m.low, id)
	m.mu.Unlock()
}

// Keeper is what a planner reports when some models may not be unloaded for a
// request: it waits, with no limit, until they fall idle or a person sends it.
type Keeper interface {
	KeptFrom(target, client string, evict []string) []string
}

// GiveUpLimit is a planner that turns a request away once it has waited this
// long for a kept or busy model, or a rule's hours; 0 = never.
type GiveUpLimit interface {
	GiveUp() time.Duration
}

// HoursGate is what a planner reports when a request may not load its model at
// this hour.
type HoursGate interface {
	HoursHold(model, client string, low bool) string
}

// ClientObserver is a planner that wants to know which app each served request
// came from, beside UsageObserver.
type ClientObserver interface {
	OnClientStart(model, client string, low bool) // low: a low priority request
	OnClientDone(model, client string)
}

// StaysLoaded is what a planner reports when a model it would unload was used
// so recently it should stay: the next prompt of the same chat or agent is
// likely seconds away, and unloading between them costs a full reload.
type StaysLoaded interface {
	// StaysLoaded reports whether model should not be unloaded for another
	// model's request yet, and for how many more seconds.
	StaysLoaded(model string) (bool, float64)
}

// WaitLimit is what a planner reports when its StaysLoaded hold has a limit: a
// request that has waited MaxWait is sent on (the model it waits for finishes
// the prompt it is on, and its newer prompts queue behind). 0 = no limit.
type WaitLimit interface {
	MaxWait() time.Duration
}
