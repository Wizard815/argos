package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nodePlacingRouter is a reportingRouter that also places models on cards.
type nodePlacingRouter struct {
	*reportingRouter
	placed map[string][]string
}

func (r *nodePlacingRouter) Placement(id string) []string { return r.placed[id] }

// useNodes gives the test a fresh node registry with a token, and puts the
// shared one back afterwards.
func useNodes(t *testing.T, token string) *nodes.Registry {
	t.Helper()
	old := nodes.Default
	reg := nodes.NewRegistry()
	reg.SetToken(token)
	nodes.Default = reg
	t.Cleanup(func() { nodes.Default = old })
	return reg
}

const heartbeat = `{"name":"pc2","url":"http://10.0.0.6:8089","reserve_gib":1,
  "gpus":[{"id":"0","name":"MI50","total_gib":16,"used_gib":0.4}],
  "files":[{"path":"small.gguf","bytes":4294967296}]}`

func postHeartbeat(s *Server, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/nodes/heartbeat", strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestNodes_HeartbeatNeedsTheToken(t *testing.T) {
	reg := useNodes(t, "")
	s := newTestServer(&stubRouter{})
	w := postHeartbeat(s, "anything", heartbeat)
	assert.Equal(t, http.StatusServiceUnavailable, w.Code, "no token on Argos: nodes are off")
	assert.Contains(t, w.Body.String(), nodes.TokenEnv)

	reg.SetToken("secret")
	assert.Equal(t, http.StatusUnauthorized, postHeartbeat(s, "wrong", heartbeat).Code)
	assert.Equal(t, http.StatusUnauthorized, postHeartbeat(s, "", heartbeat).Code)
	assert.Empty(t, reg.List())

	assert.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	require.Len(t, reg.Online(), 1)
	assert.Equal(t, "pc2", reg.Online()[0].Name)
}

func TestNodes_HeartbeatRejectsBadNames(t *testing.T) {
	useNodes(t, "secret")
	s := newTestServer(&stubRouter{})
	bad := strings.Replace(heartbeat, `"pc2"`, `"local"`, 1)
	assert.Equal(t, http.StatusBadRequest, postHeartbeat(s, "secret", bad).Code)
	bad = strings.Replace(heartbeat, `http://10.0.0.6:8089`, `file:///etc`, 1)
	assert.Equal(t, http.StatusBadRequest, postHeartbeat(s, "secret", bad).Code)
}

func TestNodes_APIShowsMachinesAndPicks(t *testing.T) {
	useNodes(t, "secret")
	cfg := config.Config{Models: map[string]config.ModelConfig{
		"small": {Cmd: "llama-server --port ${PORT} -m /app/models/small.gguf"},
	}}
	cfg.Routing.Router.Settings.Pool.Nodes.Default = []string{"local", "*"}
	local := &reportingRouter{stubRouter: &stubRouter{}, status: router.PoolStatus{
		Router: "pool", Enabled: true, Placement: true,
		Cards:  []router.PoolCardStatus{{ID: "0", CapGiB: 31}, {ID: "pc2:0", Node: "pc2", CapGiB: 15, Models: []string{"small"}}},
		Models: []router.PoolModelStatus{{ID: "small", State: "ready", SizeGiB: 6, Cards: []string{"pc2:0"}}},
	}}
	s := newTestServerWithConfig(cfg, local)
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var got nodesView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.True(t, got.Enabled)
	require.Len(t, got.Local, 1)
	require.Len(t, got.Nodes, 1)
	assert.True(t, got.Nodes[0].Online)
	require.Len(t, got.Nodes[0].Cards, 1)
	assert.Equal(t, []string{"small"}, got.Nodes[0].Cards[0].Models)
	require.Len(t, got.Models, 1)
	assert.Equal(t, "pc2", got.Models[0].Machine)
	assert.Equal(t, []string{"pc2"}, got.Models[0].FileOn)
	assert.Equal(t, []string{"local", "*"}, got.Models[0].Configured)

	put := httptest.NewRequest(http.MethodPut, "/api/nodes/models/small", strings.NewReader(`{"machines":["pc2","local"]}`))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, put)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"pc2", "local"}, nodes.Default.Pref("small"))

	put = httptest.NewRequest(http.MethodPut, "/api/nodes/models/nope", strings.NewReader(`{"machines":["pc2"]}`))
	w = httptest.NewRecorder()
	s.ServeHTTP(w, put)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestNodes_LaunchEnvForANodePlacement(t *testing.T) {
	useNodes(t, "secret")
	local := &nodePlacingRouter{reportingRouter: &reportingRouter{stubRouter: &stubRouter{}},
		placed: map[string][]string{"small": {"pc2:0", "pc2:1"}, "big": {"0", "1"}}}
	s := newTestServer(local)
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)

	env := s.placedEnv("small", nil)
	assert.Contains(t, env, "ARGOS_NODE=pc2")
	assert.Contains(t, env, "ARGOS_NODE_URL=http://10.0.0.6:8089")
	assert.Contains(t, env, "ARGOS_NODE_MODEL=small")
	assert.Contains(t, env, "HIP_VISIBLE_DEVICES=0,1", "the node's own card numbers")

	env = s.placedEnv("big", nil)
	assert.Equal(t, []string{"HIP_VISIBLE_DEVICES=0,1"}, env, "a local placement is unchanged")
	for _, e := range env {
		assert.NotContains(t, e, process.NodeEnv)
	}
}

func TestNodes_SwitchOffUnloadsItsModels(t *testing.T) {
	useNodes(t, "secret")
	cfg := config.Config{Models: map[string]config.ModelConfig{
		"small": {Cmd: "llama-server --port ${PORT} -m /app/models/small.gguf"},
		"big":   {Cmd: "llama-server --port ${PORT} -m /app/models/big.gguf"},
	}}
	stub := &stubRouter{}
	local := &reportingRouter{stubRouter: stub, status: router.PoolStatus{
		Router: "pool", Enabled: true, Placement: true,
		Cards: []router.PoolCardStatus{{ID: "0", CapGiB: 31}, {ID: "pc2:0", Node: "pc2", CapGiB: 15}},
		Models: []router.PoolModelStatus{
			{ID: "small", State: "ready", SizeGiB: 6, Cards: []string{"pc2:0"}},
			{ID: "big", State: "ready", SizeGiB: 20, Cards: []string{"0"}},
		},
	}}
	s := newTestServerWithConfig(cfg, local)
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	require.Len(t, nodes.Default.Online(), 1)

	put := func(name, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/"+name, strings.NewReader(body)))
		return w
	}
	w := put("pc2", `{"enabled":false}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"small"}, stub.unloadModels, "only the model on pc2 unloads")
	assert.True(t, nodes.Default.Disabled("pc2"))
	assert.Empty(t, nodes.Default.Online(), "the pool no longer sees pc2")
	assert.Empty(t, nodes.Default.Cards())
	assert.Empty(t, nodes.Default.URL("pc2"))

	// still listed, online and switched off, and its heartbeats keep coming
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	var got nodesView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	require.Len(t, got.Nodes, 1)
	assert.True(t, got.Nodes[0].Online)
	assert.True(t, got.Nodes[0].Disabled)

	require.Equal(t, http.StatusOK, put("pc2", `{"enabled":true}`).Code)
	assert.Len(t, nodes.Default.Cards(), 1)
	assert.Equal(t, http.StatusBadRequest, put("pc2", `{}`).Code)
	assert.Equal(t, http.StatusBadRequest, put("local", `{"enabled":false}`).Code)
}

// homeRouter is a pool that has a model to send home, and says what unloads.
type homeRouter struct {
	*reportingRouter
	asked    chan string
	unloaded chan []string
}

func (h *homeRouter) Homeward(node string, running []string) []string {
	h.asked <- node
	return []string{"small"}
}

func (h *homeRouter) Unload(_ time.Duration, models ...string) { h.unloaded <- models }

func TestNodes_ABackNodeGetsItsModelsBack(t *testing.T) {
	reg := useNodes(t, "secret")
	cfg := config.Config{Models: map[string]config.ModelConfig{
		"small": {Cmd: "llama-server --port ${PORT} -m /app/models/small.gguf"},
	}}
	local := &homeRouter{reportingRouter: &reportingRouter{stubRouter: &stubRouter{}, status: router.PoolStatus{
		Router: "pool", Enabled: true, Placement: true,
		Models: []router.PoolModelStatus{{ID: "small", State: "ready", SizeGiB: 6, Cards: []string{"0"}}},
	}}, asked: make(chan string, 4), unloaded: make(chan []string, 4)}
	s := newTestServerWithConfig(cfg, local)

	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	assert.Equal(t, "pc2", <-local.asked, "a node that connects is asked about")
	assert.Equal(t, []string{"small"}, <-local.unloaded)

	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	assert.Empty(t, local.asked, "a node that was online all along: nothing moves")

	reg.SetClock(func() time.Time { return time.Now().Add(time.Minute) })
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	assert.Equal(t, "pc2", <-local.asked, "a node that comes back is asked about")
	assert.Equal(t, []string{"small"}, <-local.unloaded)
}

func TestNodes_FilesListsEachNodesModelFiles(t *testing.T) {
	useNodes(t, "secret")
	s := newTestServer(&stubRouter{})
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes/files", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var got struct {
		Enabled bool        `json:"enabled"`
		Nodes   []nodeFiles `json:"nodes"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.True(t, got.Enabled)
	require.Len(t, got.Nodes, 1)
	assert.Equal(t, "pc2", got.Nodes[0].Name)
	assert.True(t, got.Nodes[0].Online)
	assert.Equal(t, []nodes.File{{Path: "small.gguf", Bytes: 4294967296}}, got.Nodes[0].Files)
}

func TestNodes_DefaultPickIsSetFromTheAPI(t *testing.T) {
	reg := useNodes(t, "secret")
	s := newTestServer(&stubRouter{})

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/default", strings.NewReader(`{"machines":["auto"]}`)))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{nodes.Auto}, reg.DefaultPick())

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	var got nodesView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, []string{nodes.Auto}, got.DefaultPick)

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/default", strings.NewReader(`{"machines":["bad name!"]}`)))
	assert.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/default", strings.NewReader(`{"machines":[]}`)))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, reg.DefaultPick(), "empty follows the config again")
}

func TestNodes_AnswerSpeedIsFiledForTheMachine(t *testing.T) {
	old := router.Speeds
	router.Speeds = &router.SpeedBook{}
	t.Cleanup(func() { router.Speeds = old })

	mp := &metricsMonitor{machineOf: func(string) string { return "pc2" }}
	mp.recordSpeed(ActivityLogEntry{Model: "m", Tokens: TokenMetrics{OutputTokens: 200, TokensPerSecond: 42}})
	mp.recordSpeed(ActivityLogEntry{Model: "short", Tokens: TokenMetrics{OutputTokens: 3, TokensPerSecond: 9}})
	v, ok := router.Speeds.Get("m", "pc2")
	assert.True(t, ok)
	assert.Equal(t, 42.0, v)
	_, ok = router.Speeds.Get("short", "pc2")
	assert.False(t, ok, "a short answer says little about speed")
}

func TestNodes_LaunchEnvForASplitModel(t *testing.T) {
	useNodes(t, "secret")
	local := &nodePlacingRouter{reportingRouter: &reportingRouter{stubRouter: &stubRouter{}},
		placed: map[string][]string{"huge": {"0", "1", "pc2:0"}}}
	s := newTestServer(local)
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)

	env := s.placedEnv("huge", nil)
	assert.Contains(t, env, "HIP_VISIBLE_DEVICES=0,1", "this machine's cards for llama-server here")
	assert.Contains(t, env, `ARGOS_SPLIT=[{"node":"pc2","url":"http://10.0.0.6:8089","gpus":"0"}]`)
	assert.Contains(t, env, "ARGOS_NODE_MODEL=huge")
	for _, e := range env {
		assert.False(t, strings.HasPrefix(e, process.NodeEnv+"="), "it runs here, not on the node")
	}
}

func TestNodes_SplitIsSetFromTheAPI(t *testing.T) {
	useNodes(t, "secret")
	s := newTestServer(&stubRouter{})
	s.cfg.Models = map[string]config.ModelConfig{"huge": {}}

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/models/huge", strings.NewReader(`{"machines":["pc2","local"],"split":true}`)))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, []string{"local", "pc2"}, nodes.Default.Split("huge"), "this machine runs llama-server, so it comes first")

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/models/huge", strings.NewReader(`{"machines":["pc2"],"split":true}`)))
	assert.Equal(t, http.StatusBadRequest, w.Code, "a split needs this machine and a node")

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/models/huge", strings.NewReader(`{"machines":["local"]}`)))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Nil(t, nodes.Default.Split("huge"), "a plain pick ends the split")
}

func TestNodes_PriorityIsSetFromTheAPI(t *testing.T) {
	reg := useNodes(t, "secret")
	s := newTestServer(&stubRouter{})

	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/priority", strings.NewReader(`{"priority":{"pc2":2,"local":-1}}`)))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, map[string]int{"pc2": 2, "local": -1}, reg.Priority())

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nodes", nil))
	var got nodesView
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, 2, got.Priority["pc2"])

	w = httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/api/nodes/priority", strings.NewReader(`{"priority":{"pc2":99}}`)))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}

// placedRouter says where its models run, as the pool does.
type placedRouter struct {
	*stubRouter
	on map[string]string
}

func (r *placedRouter) RunsOn(m string) string { return r.on[m] }

func TestNodes_ModelListSaysWhichPC(t *testing.T) {
	reg := useNodes(t, "")
	stub := &placedRouter{newStubRouter([]string{"a", "b"}, ""), map[string]string{"a": "pc2"}}
	s := newTestServerWithConfig(config.Config{Models: map[string]config.ModelConfig{"a": {}, "b": {}}}, stub)
	runsOn := func() map[string]any {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
		var out struct {
			Data []struct {
				ID   string
				Meta struct{ Argos map[string]any }
			}
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		got := map[string]any{}
		for _, m := range out.Data {
			if v, ok := m.Meta.Argos["runs_on"]; ok {
				got[m.ID] = v
			}
		}
		return got
	}
	assert.Empty(t, runsOn(), "nodes are off")
	reg.SetToken("secret")
	assert.Equal(t, map[string]any{"a": "pc2", "b": ""}, runsOn())
	require.NoError(t, reg.SetSpread("b", []string{"local", "pc2"}, true))
	assert.Equal(t, map[string]any{"a": "pc2", "b": "*"}, runsOn())
}
