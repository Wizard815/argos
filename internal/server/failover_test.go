package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// reachStub is a stubRouter that knows which PCs do not answer.
type reachStub struct {
	*stubRouter
	down map[string]bool
}

func (r *reachStub) UnreachableWhy(model string) string {
	if r.down[model] {
		return "not answering"
	}
	return ""
}

func failoverTestServer(t *testing.T) (*Server, *reachStub, *[]string, map[string]int) {
	t.Helper()
	cfg, err := config.LoadConfigFromReader(strings.NewReader(`
models:
  remote:
    cmd: echo ${PORT}
  here:
    cmd: echo ${PORT}
selectors:
  stt:
    strategy: failover
    targets: [remote, here]
`))
	require.NoError(t, err)
	calls := &[]string{}
	codes := map[string]int{}
	local := &reachStub{stubRouter: newStubRouter([]string{"remote", "here"}, ""), down: map[string]bool{}}
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		model := ""
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			model = r.FormValue("model")
			f, _, err := r.FormFile("file")
			if assert.NoError(t, err) {
				b, _ := io.ReadAll(f)
				assert.Equal(t, "audio", string(b), "every try gets the whole upload")
			}
		} else {
			b, _ := io.ReadAll(r.Body)
			model = gjson.GetBytes(b, "model").String()
		}
		*calls = append(*calls, model)
		w.Header().Set("X-Model", model)
		if c := codes[model]; c != 0 {
			w.WriteHeader(c)
			w.Write([]byte("broken " + model))
			return
		}
		w.Write([]byte("from " + model))
	}
	s := newTestServer(local)
	s.cfg = cfg
	s.routes()
	t.Cleanup(func() { s.store.Close() })
	return s, local, calls, codes
}

func failoverAsk(s *Server) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"stt"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func TestServer_SelectorFailover(t *testing.T) {
	s, local, calls, codes := failoverTestServer(t)

	assert.Equal(t, "from remote", failoverAsk(s).Body.String())

	// a PC that does not answer is not tried, and is used again when it returns
	local.down["remote"] = true
	*calls = nil
	assert.Equal(t, "from here", failoverAsk(s).Body.String())
	assert.Equal(t, []string{"here"}, *calls)
	local.down["remote"] = false
	assert.Equal(t, "from remote", failoverAsk(s).Body.String())

	// a failed start moves the same request on, and the target is tried last after
	codes["remote"] = http.StatusBadGateway
	*calls = nil
	w := failoverAsk(s)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "from here", w.Body.String())
	assert.Equal(t, "here", w.Header().Get("X-Model"))
	assert.Equal(t, []string{"remote", "here"}, *calls)
	*calls = nil
	failoverAsk(s)
	assert.Equal(t, []string{"here"}, *calls)

	// when every target fails the last answer is passed on
	codes["here"] = http.StatusInternalServerError
	w = failoverAsk(s)
	assert.Equal(t, http.StatusBadGateway, w.Code, "remote is tried last")
	assert.Equal(t, "broken remote", w.Body.String())
}

func TestServer_SelectorFailoverKeepsAModelsOwnError(t *testing.T) {
	s, _, calls, codes := failoverTestServer(t)
	codes["remote"] = http.StatusBadRequest
	w := failoverAsk(s)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Equal(t, []string{"remote"}, *calls)
}

func TestServer_SelectorFailoverUpload(t *testing.T) {
	s, _, calls, codes := failoverTestServer(t)
	codes["remote"] = http.StatusBadGateway
	body := "--x\r\nContent-Disposition: form-data; name=\"model\"\r\n\r\nstt\r\n" +
		"--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"a.wav\"\r\nContent-Type: audio/wav\r\n\r\naudio\r\n--x--\r\n"
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/transcriptions", strings.NewReader(body))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	assert.Equal(t, "from here", w.Body.String())
	assert.Equal(t, []string{"remote", "here"}, *calls)
}

func TestServer_FailoverCooldownEnds(t *testing.T) {
	f := newFailoverTracker()
	now := time.Now()
	f.now = func() time.Time { return now }
	f.fail("m")
	assert.True(t, f.cooling("m"))
	now = now.Add(failoverCooldown)
	assert.False(t, f.cooling("m"))
}
