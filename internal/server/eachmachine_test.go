package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func eachConfig() config.Config {
	var cfg config.Config
	cfg.Routing.Router.Use = "pool"
	cfg.Models = map[string]config.ModelConfig{
		"qwen":        {Cmd: "llama-server --port 5800 -m /models/qwen.gguf --parallel 2", Proxy: "http://127.0.0.1:5800", Aliases: []string{"q"}},
		"qwen--coder": {Cmd: "llama-server --port 5801 -m /models/qwen.gguf -c 65536", Proxy: "http://127.0.0.1:5801"},
	}
	return cfg
}

func TestEachMachine_OneCopyPerMachine(t *testing.T) {
	cfg := eachConfig()
	applyEachMachine(&cfg, map[string][]string{"qwen": {nodes.Each}}, nil, []nodes.Node{{Info: nodes.Info{Name: "pc2"}}})

	require.Contains(t, cfg.Models, "qwen--on-local")
	require.Contains(t, cfg.Models, "qwen--on-pc2")
	assert.Equal(t, []string{"local"}, cfg.Routing.Router.Settings.Pool.Nodes.Models["qwen--on-local"])
	assert.Equal(t, []string{"pc2"}, cfg.Routing.Router.Settings.Pool.Nodes.Models["qwen--on-pc2"])
	assert.True(t, cfg.Models["qwen--on-pc2"].Unlisted)
	assert.Empty(t, cfg.Models["qwen--on-pc2"].Aliases)
	assert.NotEqual(t, cfg.Models["qwen--on-local"].Proxy, cfg.Models["qwen--on-pc2"].Proxy, "each copy gets its own port")

	sel := cfg.Selectors["qwen"]
	assert.Equal(t, config.SelectorStrategySpillover, sel.Strategy)
	assert.Equal(t, []string{"qwen--on-local", "qwen--on-pc2"}, sel.Targets)
	assert.Equal(t, 2, sel.Settings.Spillover, "the first copy fills to its --parallel")
	assert.NotContains(t, cfg.Models, "qwen--coder--on-pc2", "only the model that was picked")

	assert.True(t, isGeneratedCopy("qwen--on-pc2"))
	assert.True(t, isGeneratedCopy("qwen--coder--on-local"))
	assert.False(t, isGeneratedCopy("qwen--coder"))
}

func TestEachMachine_ProfileFromConfig(t *testing.T) {
	cfg := eachConfig()
	cfg.Routing.Router.Settings.Pool.Nodes.Models = map[string][]string{"qwen--coder": {"each"}}
	applyEachMachine(&cfg, nil, nil, []nodes.Node{{Info: nodes.Info{Name: "pc2"}}})
	assert.Equal(t, []string{"qwen--coder--on-local", "qwen--coder--on-pc2"}, cfg.Selectors["qwen--coder"].Targets)
}

func TestEachMachine_NothingWithoutANode(t *testing.T) {
	cfg := eachConfig()
	applyEachMachine(&cfg, map[string][]string{"qwen": {nodes.Each}}, nil, nil)
	assert.Len(t, cfg.Models, 2, "no node yet: the model runs here as usual")
	assert.Empty(t, cfg.Selectors)

	cfg.Routing.Router.Use = "group"
	applyEachMachine(&cfg, map[string][]string{"qwen": {nodes.Each}}, nil, []nodes.Node{{Info: nodes.Info{Name: "pc2"}}})
	assert.Len(t, cfg.Models, 2, "only the pool places models on machines")
}

func TestEachMachine_PickTakesEachAlone(t *testing.T) {
	assert.Equal(t, []string{nodes.Each}, nodes.CleanMachines([]string{"local", "each", "pc2"}))
	assert.False(t, nodes.ValidName("each"), "a node cannot be called each")
}

func TestEachMachine_ListedOnce(t *testing.T) {
	cfg := eachConfig()
	applyEachMachine(&cfg, map[string][]string{"qwen": {nodes.Each}}, nil, []nodes.Node{{Info: nodes.Info{Name: "pc2"}}})
	s := newTestServerWithConfig(cfg, &stubRouter{})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var list struct {
		Data []struct{ ID string } `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	var ids []string
	for _, m := range list.Data {
		ids = append(ids, m.ID)
	}
	assert.Equal(t, 1, countOf(ids, "qwen"), "the model and its selector are one entry: %v", ids)
	assert.NotContains(t, ids, "qwen--on-pc2")
}

func countOf(list []string, s string) int {
	n := 0
	for _, v := range list {
		if v == s {
			n++
		}
	}
	return n
}
