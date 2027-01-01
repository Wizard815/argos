package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/swaputil"
)

// A request a person cancels is not handed to the next target.
func TestServer_CancelDoesNotFailOver(t *testing.T) {
	s, local, _, _ := failoverTestServer(t)
	seen := make(chan string, 4)
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var req struct{ Model string }
		_ = json.Unmarshal(b, &req)
		seen <- req.Model
		if req.Model == "remote" {
			<-r.Context().Done()
			swaputil.SendResponse(w, r, http.StatusBadGateway, "cancelled by a person")
			return
		}
		w.Write([]byte("from here"))
	}
	res := make(chan *httptest.ResponseRecorder, 1)
	go func() { res <- failoverAsk(s) }()
	require.Equal(t, "remote", <-seen)
	require.True(t, s.inflight.Cancel(s.inflight.Current().Requests[0].ID, "cancelled by a person"))
	got := <-res
	assert.Equal(t, http.StatusBadGateway, got.Code)
	assert.Contains(t, got.Body.String(), "cancelled by a person")
	assert.Empty(t, seen, "the other target was asked")
}

// Listing models never waits for an Odysseus that does not answer.
func TestServer_ListDoesNotWaitForOdysseus(t *testing.T) {
	stop, hit := make(chan struct{}), make(chan struct{}, 4)
	ody := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit <- struct{}{}
		select {
		case <-stop:
		case <-r.Context().Done():
		}
	}))
	defer ody.Close()
	defer close(stop)
	o := &config.OdysseusConfig{Enabled: true, BaseURL: ody.URL, Token: "k", OutputFile: filepath.Join(t.TempDir(), "o.yaml"), TimeoutSeconds: 4}
	s := newTestServerWithConfig(config.Config{Odysseus: o}, newStubRouter([]string{"m"}, ""))
	list := func() time.Duration {
		t0 := time.Now()
		s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/models", nil))
		return time.Since(t0)
	}
	list()
	<-hit
	assert.Less(t, list(), time.Second)
	assert.Empty(t, hit, "a second refresh started while one was running")
}

// A model spread over PCs is shown, unloaded and preloaded through its copies.
func TestServer_SpreadModelActsAsItsCopies(t *testing.T) {
	cfg := multiModelTestConfig(t)
	cfg.Hooks = config.HooksConfig{OnStartup: config.HookOnStartup{Preload: []string{"scaled"}}}
	applySpread(&cfg, map[string]string{}, map[string][]string{"scaled": {"local", "pc2"}})
	got := make(chan string, 1)
	stub := newStubRouter([]string{"scaled", "scaled--mm0", "scaled--mm1"}, "")
	stub.running = map[string]process.ProcessState{"scaled--mm0": process.StateStarting, "scaled--mm1": process.StateReady}
	stub.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		d, _ := swaputil.ReadContext(r.Context())
		got <- d.ModelID
	}
	s := newTestServerWithConfig(cfg, stub)

	assert.Equal(t, []string{"scaled--mm0", "scaled--mm1"}, s.runningCopies("scaled"))
	for _, m := range s.modelStatus() {
		if m.Id == "scaled" {
			assert.Equal(t, "ready", m.State)
		}
	}
	s.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/models/unload/scaled", nil))
	assert.Contains(t, stub.unloadModels, "scaled--mm0")
	assert.Contains(t, stub.unloadModels, "scaled--mm1")
	s.startPreload()
	assert.Equal(t, "scaled--mm0", <-got)
}

func TestServer_CacheSignatureCoversAdapters(t *testing.T) {
	sig := func(extra string) string { return cacheSignature("llama-server -m x.gguf -c 8192 " + extra) }
	plain := "model=x.gguf;ctx=8192;ctk=;ctv=;rope=;rope-scale=;rope-base=;rope-fs=;yarn=;yarn-ext=;yarn-attn=;np=;fa=;kvu=;no-kvu=;swa-full=;"
	assert.Equal(t, plain, sig("--slot-save-path /s"), "contexts saved by an older Argos must still fit")
	all := map[string]bool{}
	for _, e := range []string{"", "--lora a", "--lora b", "--lora a --lora b", "--lora-scaled a 0.5", "--lora-scaled a -0.5",
		"--control-vector v", "--override-kv k=int:1", "-hf a/b"} {
		all[sig(e)] = true
	}
	assert.Len(t, all, 9)
}

// What the slots held is forgotten when the model's process starts anew.
func TestServer_SlotsForgottenOnStart(t *testing.T) {
	sharedAffinity.noteSlot("fresh-model", 0, 1, "plan the shelves")
	_, _, _, ok := sharedAffinity.findSeen([]string{"fresh-model"}, "plan the shelves")
	require.True(t, ok)
	restoreSlots("fresh-model", "http://127.0.0.1:1", "llama-server -m x")
	_, _, _, ok = sharedAffinity.findSeen([]string{"fresh-model"}, "plan the shelves")
	assert.False(t, ok)
}

func TestServer_LongErrorMessageStaysValidUTF8(t *testing.T) {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"message": "a" + strings.Repeat("é", 400)}})
	assert.True(t, utf8.ValidString(failedErrorMessage(400, b, nil)))
}
