package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_ApplySpreadMakesACopyPerMachine(t *testing.T) {
	cfg := multiModelTestConfig(t)
	applySpread(&cfg, map[string]string{}, map[string][]string{"scaled": {"local", "pc2"}, "gone": {"local", "pc2"}})

	sel, ok := cfg.Selectors["scaled"]
	require.True(t, ok)
	assert.Equal(t, config.SelectorStrategySpillover, sel.Strategy)
	assert.Equal(t, []string{"scaled--mm0", "scaled--mm1"}, sel.Targets)
	assert.Equal(t, 2, sel.Settings.Spillover, "a copy fills to its --parallel before the next one")
	nm := cfg.Routing.Router.Settings.Pool.Nodes.Models
	assert.Equal(t, []string{"local"}, nm["scaled--mm0"])
	assert.Equal(t, []string{"pc2"}, nm["scaled--mm1"], "each copy may only run on its own machine")
	assert.True(t, cfg.Models["scaled--mm1"].Unlisted)
	assert.NotEqual(t, modelPort(cfg.Models["scaled--mm0"]), modelPort(cfg.Models["scaled--mm1"]))
	assert.Equal(t, "pc2", spreadCopyMachine(cfg, "scaled--mm1"))
	_, made := cfg.Selectors["gone"]
	assert.False(t, made, "a model that no longer exists is skipped")
}

func TestServer_ApplySpreadLeavesMultiModelAlone(t *testing.T) {
	cfg := multiModelTestConfig(t)
	applySpread(&cfg, map[string]string{"scaled": ModeMultiModel}, map[string][]string{"scaled": {"local", "pc2"}})
	_, made := cfg.Selectors["scaled"]
	assert.False(t, made)
}

func TestServer_SpreadSkipsACopyOnAnOfflineNode(t *testing.T) {
	useNodes(t, "secret")
	cfg := multiModelTestConfig(t)
	applySpread(&cfg, map[string]string{}, map[string][]string{"scaled": {"pc2", "local"}})
	s := newTestServerWithConfig(cfg, &stubRouter{})
	tracker := newSelectorSpilloverTracker(cfg)
	tracker.skip = s.spreadCopyDown

	got, err := strategySpillover("scaled", tracker, map[string]process.ProcessState{}, "")
	require.NoError(t, err)
	assert.Equal(t, "scaled--mm1", got, "pc2 never connected: its copy is skipped")

	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	tracker.release("scaled", got)
	got, _ = strategySpillover("scaled", tracker, map[string]process.ProcessState{}, "")
	assert.Equal(t, "scaled--mm0", got, "pc2 is online: its copy, first in the pick, is used")
}

func TestNodes_SpreadPickReloadsAndShowsAsOneRow(t *testing.T) {
	useNodes(t, "secret")
	cfg := config.Config{Models: map[string]config.ModelConfig{
		"small": {Cmd: "llama-server --port 9001 -m /app/models/small.gguf"},
	}}
	applySpread(&cfg, map[string]string{}, map[string][]string{"small": {"local", "pc2"}})
	local := &reportingRouter{stubRouter: &stubRouter{}, status: router.PoolStatus{
		Router: "pool", Enabled: true, Placement: true,
		Models: []router.PoolModelStatus{{ID: "small", State: "stopped"},
			{ID: "small--mm0", State: "ready", Cards: []string{"0"}}, {ID: "small--mm1", State: "ready", Cards: []string{"pc2:0"}}},
	}}
	s := newTestServerWithConfig(cfg, local)
	reloads := 0
	done := make(chan struct{}, 1)
	s.SetReloader(func() { reloads++; done <- struct{}{} })

	put := httptest.NewRequest(http.MethodPut, "/api/nodes/models/small", strings.NewReader(`{"machines":["local","pc2"],"spread":true}`))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, put)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	<-done
	assert.Equal(t, 1, reloads)
	assert.Equal(t, []string{"local", "pc2"}, nodes.Default.Spread()["small"])

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	var got nodesView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.Models, 1, "the copies fold into their model")
	assert.True(t, got.Models[0].Spread)
	assert.Equal(t, "local + pc2", got.Models[0].Machine)

	bad := httptest.NewRequest(http.MethodPut, "/api/nodes/models/small", strings.NewReader(`{"machines":["pc2"],"spread":true}`))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, bad)
	assert.Equal(t, http.StatusBadRequest, w.Code, "one machine is not a spread")

	back := httptest.NewRequest(http.MethodPut, "/api/nodes/models/small", strings.NewReader(`{"machines":["local"]}`))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, back)
	require.Equal(t, http.StatusOK, w.Code)
	<-done
	assert.Empty(t, nodes.Default.Spread(), "a plain pick ends the spread, and reloads to drop the copies")
}
