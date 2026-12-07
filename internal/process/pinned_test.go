package process

import (
	"fmt"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
)

// A kept model (pool.persistent) is not unloaded by its idle TTL, and unpinning it starts a fresh
// TTL instead of unloading it at once.
func TestProcessCommand_PinnedModelOutlivesItsTTL(t *testing.T) {
	skipIfNoSimpleResponder(t)
	t.Cleanup(func() { SetPinned(nil) })

	cmd, port := simpleResponderCmd(t, "-silent")
	p := newProcessCommand(t, config.ModelConfig{
		Cmd:                cmd,
		Proxy:              fmt.Sprintf("http://127.0.0.1:%d", port),
		CheckEndpoint:      "/health",
		HealthCheckTimeout: 10,
		UnloadAfter:        3,
		UnloadTimeout:      1,
	})
	SetPinned([]string{t.Name()})

	runErr := runAsync(t, p)
	defer func() {
		if p.State() == StateReady {
			_ = p.Stop(testStopTimeout)
		}
		select {
		case <-runErr:
		case <-time.After(testReturnTimeout):
		}
	}()

	time.Sleep(5 * time.Second)
	if got := p.State(); got != StateReady {
		t.Fatalf("pinned process after 5s with ttl=3s = %s, want ready", got)
	}

	SetPinned(nil)
	// the pin refreshes the idle clock once a second, so it can be up to a second old when unpinned
	time.Sleep(1200 * time.Millisecond)
	if got := p.State(); got != StateReady {
		t.Fatalf("1.2s after unpinning with ttl=3s = %s, want ready (a fresh TTL)", got)
	}
	deadline := time.Now().Add(6 * time.Second)
	for p.State() == StateReady && time.Now().Before(deadline) {
		time.Sleep(200 * time.Millisecond)
	}
	if got := p.State(); got == StateReady {
		t.Fatalf("unpinned process still %s 5s after its TTL", got)
	}
}

func TestSetPinned(t *testing.T) {
	t.Cleanup(func() { SetPinned(nil) })
	if IsPinned("a") {
		t.Fatal("nothing pinned yet")
	}
	SetPinned([]string{"a", "b"})
	if !IsPinned("a") || !IsPinned("b") || IsPinned("c") {
		t.Fatal("pinned set wrong")
	}
	SetPinned(nil)
	if IsPinned("a") {
		t.Fatal("SetPinned(nil) should clear")
	}
}
