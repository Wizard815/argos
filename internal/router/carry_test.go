package router

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func carryRouter(t *testing.T, planner *stubPlanner, procs map[string]process.Process) *baseRouter {
	t.Helper()
	b, err := newBaseRouter("test", config.Config{HealthCheckTimeout: 5}, procs, logmon.NewWriter(io.Discard), planner)
	require.NoError(t, err)
	go b.run()
	t.Cleanup(func() { _ = b.Shutdown(time.Second) })
	return b
}

// Two cards, x pinned to the first, and a model split over both by free
// memory. x is up, so a request for it must not unload the other.
func TestPool_ReadyModelDoesNotUnloadASplitOne(t *testing.T) {
	p, now := newTestCardPool([]float64{32, 32}, map[string]float64{"x": 10, "big": 46})
	p.pins["x"] = []string{"0"}
	start(p, "x")
	require.Empty(t, p.EvictionFor("big", []string{"x"}))
	start(p, "big", "x")
	*now = now.Add(time.Hour)

	x, big := newFakeProcess("x"), newFakeProcess("big")
	x.markReady()
	big.markReady()
	r := newTestPoolRouter(t, p, map[string]process.Process{"x": x, "big": big})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, newRequest("x"))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Zero(t, big.stopCalls.Load())
}

func TestPool_HopelessLoadSparesOtherCards(t *testing.T) {
	p, _ := newTestCardPool([]float64{32, 32}, map[string]float64{"kept": 26, "small": 4, "other": 10, "t": 20})
	p.persistent["kept"] = true
	p.pins["kept"], p.pins["small"], p.pins["t"], p.pins["other"] = []string{"0"}, []string{"0"}, []string{"0"}, []string{"1"}
	start(p, "kept")
	start(p, "small", "kept")
	start(p, "other", "kept", "small")
	assert.Equal(t, []string{"small"}, p.EvictionFor("t", []string{"kept", "other", "small"}))
}

func TestPool_ReloadKeepsWhatItKnowsOfAModel(t *testing.T) {
	old, now := newTestCardPool([]float64{32, 32}, map[string]float64{"emb": 20, "n": 30})
	old.onCPU["emb"] = true
	old.lastUsed["emb"], old.loadTime["emb"] = *now, 9*time.Second
	old.placed["n"], old.shares = []string{"0", "1"}, map[string]map[string]float64{"n": {"0": 25, "1": 5}}

	next, _ := newTestCardPool([]float64{32, 32}, map[string]float64{"emb": 20, "n": 30})
	next.restore((&Pool{swapper: old}).Placements([]string{"emb", "n"}))
	assert.True(t, next.runsOnCPU("emb"))
	assert.Zero(t, next.usage("emb", next.cards[0]))
	assert.Equal(t, *now, next.lastUsed["emb"])
	assert.Equal(t, 9*time.Second, next.loadTime["emb"])
	assert.Equal(t, 25.0, next.usage("n", next.cards[0]))
}

func TestPool_ModelCarriedMidAnswerIsNotUnloaded(t *testing.T) {
	a := newFakeProcess("a")
	a.markReady()
	a.serveBlock = make(chan struct{})
	b := newFakeProcess("b")
	b.autoReady = true
	sizes := map[string]float64{"a": 20, "b": 20}
	op, _ := newTestPool(30, sizes)
	old := newTestPoolRouter(t, op, map[string]process.Process{"a": a})
	first := make(chan int, 1)
	go func() { w := httptest.NewRecorder(); old.ServeHTTP(w, newRequest("a")); first <- w.Code }()
	waitSignal(t, a.serveStarted, "serve")

	np, _ := newTestPool(30, sizes)
	next := newTestPoolRouter(t, np, map[string]process.Process{"a": newFakeProcess("a"), "b": b})
	next.Adopt(old.DetachRunning([]string{"a"}))
	require.NoError(t, old.Shutdown(time.Second))

	second := make(chan int, 1)
	go func() { w := httptest.NewRecorder(); next.ServeHTTP(w, newRequest("b")); second <- w.Code }()
	select {
	case <-second:
		t.Fatal("b loaded while a was answering")
	case <-time.After(1200 * time.Millisecond): // past a scheduler tick
	}
	assert.Zero(t, a.stopCalls.Load())
	close(a.serveBlock)
	assert.Equal(t, http.StatusOK, <-first)
	assert.Equal(t, http.StatusOK, <-second)
}

// Both forms of a model handed over while the old router still works with it.
func TestBaseRouter_HandedOverModelIsSentOn(t *testing.T) {
	a := newFakeProcess("a")
	b := carryRouter(t, &stubPlanner{}, map[string]process.Process{"a": a})
	waiter := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { b.ServeHTTP(waiter, newRequest("a")); close(done) }()
	waitSignal(t, a.runStarted, "run")
	b.DetachRunning([]string{"a"})
	a.markReady()
	<-done
	assert.Contains(t, waiter.Body.String(), "is shutting down")

	w := httptest.NewRecorder()
	b.ServeHTTP(w, newRequest("a"))
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.Contains(t, w.Body.String(), "is shutting down")
}

func TestBaseRouter_TargetHandedOverDuringItsSwap(t *testing.T) {
	x, big := newFakeProcess("x"), newFakeProcess("big")
	x.markReady()
	big.markReady()
	big.stopBlock = make(chan struct{})
	b := carryRouter(t, &stubPlanner{evict: map[string][]string{"x": {"big"}}}, map[string]process.Process{"x": x, "big": big})
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { b.ServeHTTP(w, newRequest("x")); close(done) }()
	waitSignal(t, big.stopStarted, "stop")
	b.DetachRunning([]string{"x"})
	close(big.stopBlock)
	<-done
	assert.Contains(t, w.Body.String(), "is shutting down")
}

func TestBaseRouter_ReloadsLeaveNoGoroutines(t *testing.T) {
	logs := logmon.NewWriter(io.Discard) // one: each has a goroutine of its own
	before := runtime.NumGoroutine()
	var carried []process.Process
	for range 3 {
		procs := map[string]process.Process{}
		b, err := newBaseRouter("test", config.Config{HealthCheckTimeout: 5}, procs, logs, &stubPlanner{})
		require.NoError(t, err)
		for _, id := range []string{"a", "b", "c", "d", "e"} {
			p, err := process.New(b.procCtx, id, config.ModelConfig{Cmd: "sleep 1"}, logs, logs)
			require.NoError(t, err)
			procs[id] = p
		}
		go b.run()
		for _, p := range b.DetachRunning([]string{"a"}) {
			carried = append(carried, p)
		}
		require.NoError(t, b.Shutdown(time.Second))
	}
	for _, p := range carried {
		retire(p)
	}
	assert.Eventually(t, func() bool { return runtime.NumGoroutine() <= before+2 }, 3*time.Second, 20*time.Millisecond)
}

func TestCrashWatch_UnloadWhileLoadingIsNoCrash(t *testing.T) {
	WatchExits()
	const id = "unloaded-while-loading"
	p, err := process.New(context.Background(), id, config.ModelConfig{Cmd: "sleep 100", Proxy: "http://127.0.0.1:1", CheckEndpoint: "/health"},
		logmon.NewWriter(io.Discard), logmon.NewWriter(io.Discard))
	require.NoError(t, err)
	t.Cleanup(p.Retire)
	for range crashLimit {
		go func() { _ = p.EnsureReady(context.Background(), 30*time.Second) }()
		require.Eventually(t, func() bool { return p.State() == process.StateStarting }, time.Second, time.Millisecond)
		require.NoError(t, p.Stop(time.Second))
	}
	time.Sleep(100 * time.Millisecond) // state events are delivered apart
	_, blocked := Crashes.Blocked(id)
	assert.False(t, blocked)
}
