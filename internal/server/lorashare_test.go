package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/swaputil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func loraShareConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.LoadConfigFromReader(strings.NewReader(`
models:
  qwen--plain:
    cmd: echo ${PORT} --lora a.gguf --lora b.gguf --lora-init-without-apply
    lora:
      scales: [0, 0]
  qwen--pirate:
    cmd: echo ${PORT} --lora a.gguf --lora b.gguf --lora-init-without-apply
    lora:
      host: qwen--plain
      scales: [0.7, 0]
  other:
    cmd: echo ${PORT}
`))
	require.NoError(t, err)
	return cfg
}

func TestServer_LoraShare_ProfileRunsOnHostWithItsStrengths(t *testing.T) {
	local := newStubRouter([]string{"qwen--plain", "qwen--pirate", "other"}, "")
	var received swaputil.ReqContextData
	var body []byte
	var header string
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		received, _ = swaputil.ReadContext(r.Context())
		body, _ = io.ReadAll(r.Body)
		header = r.Header.Get(HeaderLoraProfile)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{}`))
	}
	s := selectorTestServer(t, loraShareConfig(t), local)

	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"qwen--pirate","messages":[],"lora":[{"id":1,"scale":2}]}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	assert.Equal(t, "qwen--plain", received.ModelID, "served by the host's process")
	assert.Equal(t, "qwen--plain", gjson.GetBytes(body, "model").String())
	assert.JSONEq(t, `[{"id":0,"scale":0.7},{"id":1,"scale":0}]`, gjson.GetBytes(body, "lora").Raw,
		"the profile's strengths replace what the app sent")
	assert.Equal(t, "qwen--pirate", header)

	// the host's own requests: its strengths (all off), never the app's
	req = httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"qwen--plain","lora":[{"id":0,"scale":1}]}`))
	req.Header.Set("Content-Type", "application/json")
	s.ServeHTTP(httptest.NewRecorder(), req)
	assert.Equal(t, "qwen--plain", received.ModelID)
	assert.JSONEq(t, `[{"id":0,"scale":0},{"id":1,"scale":0}]`, gjson.GetBytes(body, "lora").Raw)
	assert.Empty(t, header)

	// a model with no LoRA profiles is left alone
	req = httptest.NewRequest(http.MethodPost, "/v1/chat/completions",
		strings.NewReader(`{"model":"other","lora":[{"id":0,"scale":1}]}`))
	req.Header.Set("Content-Type", "application/json")
	s.ServeHTTP(httptest.NewRecorder(), req)
	assert.Equal(t, `[{"id":0,"scale":1}]`, gjson.GetBytes(body, "lora").Raw)

	assert.Equal(t, "qwen--plain", s.effectiveModelID("qwen--pirate"), "the UI shows the host's state")
}

func TestServer_LoraShare_LoadingAProfileStartsItsHost(t *testing.T) {
	local := newStubRouter([]string{"qwen--plain", "qwen--pirate"}, "")
	var model string
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		data, _ := swaputil.ReadContext(r.Context())
		model = data.ModelID
		w.WriteHeader(http.StatusOK)
	}
	s := selectorTestServer(t, loraShareConfig(t), local)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/upstream/qwen--pirate/health", nil))
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "qwen--plain", model, "the host starts, not a second copy")
}

func TestServer_LoraShare_ConfigChecksHost(t *testing.T) {
	for _, tc := range []struct{ yaml, want string }{
		{"  p:\n    cmd: echo ${PORT}\n    lora: {host: nope, scales: [1]}\n", "no model"},
		{"  h:\n    cmd: echo ${PORT}\n    lora: {scales: [0, 0]}\n  p:\n    cmd: echo ${PORT}\n    lora: {host: h, scales: [1]}\n", "loads 2 LoRAs"},
	} {
		_, err := config.LoadConfigFromReader(strings.NewReader("models:\n" + tc.yaml))
		require.Error(t, err)
		assert.Contains(t, err.Error(), tc.want)
	}
}
