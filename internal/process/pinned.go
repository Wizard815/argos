package process

import "sync/atomic"

// pinned holds the models the pool must keep loaded (routing.router.settings.pool.persistent,
// Schedule -> Live -> keep). The TTL unloader skips them: "never evict" used to mean only "never
// evicted to make room", so a kept model still went after its idle TTL (15 minutes by default) and
// the app that pinned it paid for a cold load on its next request.
//
// It is a process-wide set rather than a field of the model's config on purpose. A changed config
// restarts a running model on reload, so pinning a loaded model by changing its TTL would unload it
// once to keep it loaded. The set is swapped on every config load and read by id, so models carried
// over a reload pick the new set up with no restart.
var pinned atomic.Pointer[map[string]bool]

// SetPinned replaces the set of models the TTL unloader leaves alone.
func SetPinned(ids []string) {
	m := make(map[string]bool, len(ids))
	for _, id := range ids {
		m[id] = true
	}
	pinned.Store(&m)
}

// IsPinned reports whether the TTL unloader should leave this model loaded.
func IsPinned(id string) bool {
	m := pinned.Load()
	return m != nil && (*m)[id]
}
