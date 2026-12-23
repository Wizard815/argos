package server

import (
	"encoding/json"
	"io"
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

// offlineRouter is a pool where the models in on run on pc2 and have nowhere
// else to go once it is offline.
type offlineRouter struct {
	*reportingRouter
	on map[string]bool
}

func (r *offlineRouter) OfflineWhy(m string) string {
	if r.on[m] && len(nodes.Default.OfflineTargets()) > 0 {
		return m + " cannot start: pc2 (fan)"
	}
	return ""
}
func (r *offlineRouter) OfflineLaunch(m string, _ []string) string { return r.OfflineWhy(m) }
func (r *offlineRouter) OnOffline(running []string) []string {
	var out []string
	for _, id := range running {
		if r.on[id] {
			out = append(out, id)
		}
	}
	return out
}
func (r *offlineRouter) Launchers() map[string]string {
	return map[string]string{"there": "pc2", "odd": "mystery"}
}

func offlineServer(t *testing.T) (*Server, *offlineRouter) {
	useNodes(t, "secret")
	cfg, err := config.LoadConfigFromReader(strings.NewReader(`
models:
  there: {cmd: "remote-llama pc2 --port ${PORT}"}
  here: {cmd: "llama-server --port ${PORT}"}
  odd: {cmd: "remote-llama mystery --port ${PORT}"}
selectors:
  pinned: {strategy: pin, targets: [there, here]}
  warmed: {strategy: warm, targets: [there, here]}
  stuck: {strategy: pin, targets: [there]}
`))
	require.NoError(t, err)
	stub := newStubRouter([]string{"there", "here", "odd"}, "")
	stub.running = map[string]process.ProcessState{"there": process.StateReady, "here": process.StateReady}
	stub.serveHTTP = func(w http.ResponseWriter, r *http.Request) { io.Copy(w, r.Body) }
	local := &offlineRouter{reportingRouter: &reportingRouter{stubRouter: stub, status: router.PoolStatus{
		Cards: []router.PoolCardStatus{{ID: "0"}, {ID: "pc2:0", Node: "pc2"}}}}, on: map[string]bool{"there": true}}
	s := newTestServerWithConfig(cfg, local)
	require.Equal(t, http.StatusOK, postHeartbeat(s, "secret", heartbeat).Code)
	return s, local
}

func sendOffline(s *Server, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	s.ServeHTTP(w, req)
	return w
}

func TestNodes_OfflineUnloadsAndRefuses(t *testing.T) {
	s, local := offlineServer(t)
	w := sendOffline(s, "PUT", "/api/nodes/offline", `{"target":"pc2","offline":true,"note":"fan"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got struct {
		Unloaded, Blocked []string
		Unlinked          map[string][]string `json:"unlinked_launchers"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, []string{"there"}, got.Unloaded)
	assert.Equal(t, []string{"there"}, local.unloadModels)
	assert.Equal(t, []string{"there"}, got.Blocked)
	assert.Equal(t, map[string][]string{"mystery": {"odd"}}, got.Unlinked, "says what it cannot stop")

	for _, m := range []string{"there", "stuck"} {
		w = sendOffline(s, "POST", "/v1/chat/completions", `{"model":"`+m+`"}`)
		assert.Equal(t, http.StatusServiceUnavailable, w.Code, m)
		assert.Contains(t, w.Body.String(), "pc2 (fan)", m)
	}
	assert.Equal(t, http.StatusServiceUnavailable, sendOffline(s, "GET", "/upstream/there/health", "").Code)
	for _, m := range []string{"pinned", "warmed", "here"} {
		w = sendOffline(s, "POST", "/v1/chat/completions", `{"model":"`+m+`"}`)
		assert.Equal(t, http.StatusOK, w.Code, m)
		assert.Contains(t, w.Body.String(), `"here"`, m)
	}
	assert.Error(t, s.launchGuard("there", nil, nil), "no other way to start it either")
	assert.NoError(t, s.launchGuard("here", nil, nil))

	var view nodesView
	require.NoError(t, json.Unmarshal(sendOffline(s, "GET", "/api/nodes", "").Body.Bytes(), &view))
	assert.Equal(t, map[string]string{"pc2": "fan"}, view.Offline)

	require.Equal(t, http.StatusOK, sendOffline(s, "PUT", "/api/nodes/offline", `{"target":"pc2","offline":false}`).Code)
	w = sendOffline(s, "POST", "/v1/chat/completions", `{"model":"pinned"}`)
	assert.Contains(t, w.Body.String(), `"there"`, "back to its first target")
}

func TestNodes_OfflineChecksTheTarget(t *testing.T) {
	s, _ := offlineServer(t)
	for body, code := range map[string]int{
		`{"target":"pc2"}`:                  http.StatusBadRequest,
		`{"target":"local","offline":true}`: http.StatusBadRequest,
		`{"target":"pc3","offline":true}`:   http.StatusNotFound,
		`{"target":"pc2:7","offline":true}`: http.StatusNotFound,
		`{"target":"9","offline":true}`:     http.StatusNotFound,
		`{"target":"0","offline":true}`:     http.StatusOK,
		`{"target":"pc2:0","offline":true}`: http.StatusOK,
		`{"target":"gone","offline":false}`: http.StatusOK,
	} {
		assert.Equal(t, code, sendOffline(s, "PUT", "/api/nodes/offline", body).Code, body)
	}
	assert.Equal(t, []string{"0", "pc2:0"}, nodes.Default.OfflineTargets())

	plain := newTestServerWithConfig(config.Config{}, &stubRouter{})
	assert.Equal(t, http.StatusConflict, sendOffline(plain, "PUT", "/api/nodes/offline", `{"target":"0","offline":true}`).Code)
}
