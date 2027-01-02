package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func sharingTestServer(t *testing.T, strategy string) (*Server, *[]string, map[string]int) {
	t.Helper()
	cfg, err := config.LoadConfigFromReader(strings.NewReader(`
routing:
  router:
    use: pool
models:
  share-main:
    cmd: echo ${PORT}
  share-p4:
    cmd: echo ${PORT}
selectors:
  home:
    strategy: ` + strategy + `
    targets: [share-main, share-p4]
`))
	require.NoError(t, err)
	calls, codes := &[]string{}, map[string]int{}
	local := newStubRouter([]string{"share-main", "share-p4"}, "")
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		model := gjson.GetBytes(b, "model").String()
		*calls = append(*calls, model)
		if c := codes[model]; c != 0 {
			w.WriteHeader(c)
		}
		w.Write([]byte("from " + model))
	}
	s := newTestServer(local)
	s.cfg = cfg
	s.routes()
	t.Cleanup(func() {
		s.store.Close()
		router.Crashes.Clear("share-main")
		router.Crashes.Clear("share-p4")
	})
	return s, calls, codes
}

func askHome(s *Server) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"home"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w
}

func crashThrice(id string) {
	for range 3 {
		router.Crashes.State(id, "ready", "stopped")
	}
}

func TestServer_SelectorSkipsACopyStoppedAfterCrashes(t *testing.T) {
	for _, strategy := range []string{"spillover", "warm"} {
		t.Run(strategy, func(t *testing.T) {
			s, calls, _ := sharingTestServer(t, strategy)
			crashThrice("share-main")

			w := askHome(s)
			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "from share-p4", w.Body.String())
			assert.Equal(t, []string{"share-p4"}, *calls)

			crashThrice("share-p4")
			w = askHome(s)
			assert.Equal(t, http.StatusServiceUnavailable, w.Code, "no copy left: say why")
			assert.Contains(t, w.Body.String(), "crashed 3 times")
		})
	}
}

func TestServer_SelectorTriesTheOtherCopyWhenOneFails(t *testing.T) {
	for _, strategy := range []string{"spillover", "warm"} {
		t.Run(strategy, func(t *testing.T) {
			s, calls, codes := sharingTestServer(t, strategy)
			codes["share-main"] = http.StatusBadGateway
			for range 3 {
				*calls = nil
				w := askHome(s)
				assert.Equal(t, http.StatusOK, w.Code)
				assert.Equal(t, "from share-p4", w.Body.String())
				assert.Contains(t, *calls, "share-p4")
			}
		})
	}
}
