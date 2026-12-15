package server

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type dipFake struct {
	mu    sync.Mutex
	slots []router.Slot
	crowd map[int]float64
}

func (f *dipFake) set(n int, tps float64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.slots = nil
	for i := 0; i < n; i++ {
		f.slots = append(f.slots, router.Slot{ID: i, Phase: router.PhaseGenerating, GenTokensPerSecond: tps, Prefill: router.Prefill{Updated: time.Now()}})
	}
}

func dipServer(t *testing.T, extra string) (*Server, *dipFake, chan struct{}) {
	t.Helper()
	cfg, err := config.LoadConfigFromReader(strings.NewReader(`
routing:
  router:
    use: pool
    settings:
      pool:
        answerFirst:
          auto: false
        dipGuard:
          maxDipPercent: 40
          maxWaitSeconds: 5
` + extra + `
models:
  m:
    cmd: llama-server --port ${PORT} -m /x.gguf --parallel 4
  solo:
    cmd: llama-server --port ${PORT} -m /y.gguf
`))
	require.NoError(t, err)
	stub := newStubRouter([]string{"m", "solo"}, "ok")
	release := make(chan struct{})
	stub.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.WriteHeader(http.StatusOK)
	}
	s := profileTestServer(t, cfg, stub)
	f := &dipFake{crowd: map[int]float64{}}
	s.dip.poll = 10 * time.Millisecond
	s.dip.slots = func(model string) []router.Slot {
		f.mu.Lock()
		defer f.mu.Unlock()
		if model != "m" {
			return nil
		}
		return append([]router.Slot(nil), f.slots...)
	}
	s.dip.solo = func(model string) (float64, bool) { return 40, model == "m" }
	s.dip.crowdAt = func(model string, n int) (router.Crowd, bool) {
		f.mu.Lock()
		defer f.mu.Unlock()
		r, ok := f.crowd[n]
		return router.Crowd{Chats: n, Ratio: r, Samples: 3}, ok
	}
	return s, f, release
}

func postAsync(s *Server, model string) chan int {
	ch := make(chan int, 1)
	go func() { ch <- post(s, chatBody(model, "hi")) }()
	return ch
}

func waiting(ch chan int) bool {
	select {
	case <-ch:
		return false
	case <-time.After(150 * time.Millisecond):
		return true
	}
}

func chatsIn(s *Server, model string) int {
	s.dip.mu.Lock()
	defer s.dip.mu.Unlock()
	return s.dip.chats[model]
}

// Two chats answer at 20 of 40 t/s each: a 50% dip, past the 40% the guard
// allows, so a third waits, marked held, until one finishes and the speed is
// back.
func TestDipGuard_HoldsANewChatWhileTheChatsItHasDipTooFar(t *testing.T) {
	s, f, release := dipServer(t, "")
	a, b := postAsync(s, "m"), postAsync(s, "m")
	require.Eventually(t, func() bool { return chatsIn(s, "m") == 2 }, time.Second, 5*time.Millisecond)
	f.set(2, 20)

	c := postAsync(s, "m")
	require.True(t, waiting(c), "a third chat went in while two answered at half speed")
	var held string
	for _, e := range s.inflight.Current().Requests {
		if e.Metadata["held"] != "" {
			held = e.Metadata["held"]
		}
	}
	assert.Contains(t, held, "dip guard")
	assert.Contains(t, held, "50%")

	f.set(1, 34) // one finished, the other is back to 85%
	release <- struct{}{}
	require.Eventually(t, func() bool { return chatsIn(s, "m") == 2 }, 2*time.Second, 5*time.Millisecond, "the held chat went in")
	close(release)
	for _, ch := range []chan int{a, b, c} {
		assert.Equal(t, http.StatusOK, <-ch)
	}
	assert.Equal(t, 0, chatsIn(s, "m"))
}

// The model was seen with three chats at once answering at 30% each: with two
// in, a third waits even though the two answer fast now. A model with one slot
// is never held.
func TestDipGuard_HoldsTheChatThatWouldCauseALearnedDip(t *testing.T) {
	s, f, release := dipServer(t, "")
	defer close(release)
	f.crowd[3] = 0.3
	f.crowd[2] = 0.9
	postAsync(s, "m")
	postAsync(s, "m")
	require.Eventually(t, func() bool { return chatsIn(s, "m") == 2 }, time.Second, 5*time.Millisecond, "two chats at 90% each are fine")
	f.set(2, 38)
	assert.True(t, waiting(postAsync(s, "m")), "a third would take each to 30%")
	assert.False(t, s.dipApplies("solo"), "a one-slot model has no chats to share")
}

// minChats always run together; the longest wait sends a held chat anyway;
// switched off nothing waits.
func TestDipGuard_MinChatsLongestWaitAndOff(t *testing.T) {
	s, f, release := dipServer(t, "          minChats: 2\n")
	defer close(release)
	f.crowd[2] = 0.1
	f.crowd[3] = 0.1
	postAsync(s, "m")
	require.Eventually(t, func() bool { return chatsIn(s, "m") == 1 }, time.Second, 5*time.Millisecond)
	postAsync(s, "m")
	require.Eventually(t, func() bool { return chatsIn(s, "m") == 2 }, time.Second, 5*time.Millisecond, "the second of minChats 2 is not held")

	cfg := s.cfg.Routing.Router.Settings.Pool.DipGuard
	cfg.MaxWaitSeconds = 1
	start := time.Now()
	require.True(t, s.dipEnter(context.Background(), "m", "x", cfg, func(string) {}))
	assert.GreaterOrEqual(t, time.Since(start), 900*time.Millisecond, "held until the longest wait")
	assert.Equal(t, 3, chatsIn(s, "m"))

	off, _, release2 := dipServer(t, "          enabled: false\n")
	defer close(release2)
	assert.False(t, off.dipApplies("m"))
	assert.True(t, s.dipApplies("m"))
}

// A held chat whose client leaves gives up its place and counts for nothing.
func TestDipGuard_AChatWhoseClientLeavesIsDropped(t *testing.T) {
	s, f, release := dipServer(t, "")
	defer close(release)
	f.crowd[2] = 0.1
	postAsync(s, "m")
	require.Eventually(t, func() bool { return chatsIn(s, "m") == 1 }, time.Second, 5*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() {
		done <- s.dipEnter(ctx, "m", "x", s.cfg.Routing.Router.Settings.Pool.DipGuard, func(string) {})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	assert.False(t, <-done)
	assert.Equal(t, 1, chatsIn(s, "m"))
	s.dip.mu.Lock()
	assert.Empty(t, s.dip.waiting)
	s.dip.mu.Unlock()
}

func TestConfig_DipGuardDefaultsAndLimits(t *testing.T) {
	var d config.DipGuardConfig
	assert.True(t, d.On())
	assert.InDelta(t, 0.5, d.Keep(), 1e-9)
	assert.Equal(t, 1, d.Min())
	assert.Equal(t, time.Minute, d.Wait())
	_, err := config.LoadConfigFromReader(strings.NewReader(`
routing:
  router:
    use: pool
    settings:
      pool:
        dipGuard:
          maxDipPercent: 100
models:
  m:
    cmd: llama-server --port ${PORT} -m /x.gguf
`))
	assert.ErrorContains(t, err, "dipGuard")
}
