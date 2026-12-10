package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ctxServer is a Server with model "par" (3 slots, saves slots) running
// against a fake llama-server that records slot actions.
func ctxServer(t *testing.T, extraCmd, file string) (*Server, *[]string, *[]int) {
	t.Helper()
	var mu sync.Mutex
	calls := &[]string{}
	llama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/slots" {
			w.Write([]byte(`[{"id":0,"n_prompt_tokens":4096},{"id":1,"n_prompt_tokens":300},{"id":2}]`))
			return
		}
		var body struct{ Filename string }
		json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		*calls = append(*calls, r.URL.Path+"?"+r.URL.RawQuery+" "+body.Filename)
		mu.Unlock()
		switch r.URL.Query().Get("action") {
		case "save":
			w.Write([]byte(`{"id_slot":0,"filename":"x","n_saved":4096,"n_written":123456}`))
		case "restore":
			w.Write([]byte(`{"id_slot":0,"filename":"x","n_restored":4096,"n_read":123456}`))
		}
	}))
	t.Cleanup(llama.Close)
	cfg, err := config.LoadConfigFromReader(strings.NewReader(`
savedContextsFile: "` + file + `"
models:
  par:
    cmd: llama-server --port ${PORT} -m /x.gguf -c 65536 --parallel 3 ` + extraCmd + `
    proxy: ` + llama.URL + `
  plain:
    cmd: llama-server --port ${PORT} -m /y.gguf
    proxy: ` + llama.URL + `
`))
	require.NoError(t, err)
	stub := newStubRouter([]string{"par", "plain"}, "ok")
	stub.running = map[string]process.ProcessState{"par": process.StateReady, "plain": process.StateReady}
	slots := &[]int{}
	stub.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		var got struct {
			Slot *int `json:"id_slot"`
		}
		json.NewDecoder(r.Body).Decode(&got)
		mu.Lock()
		if got.Slot != nil {
			*slots = append(*slots, *got.Slot)
		} else {
			*slots = append(*slots, -1)
		}
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}
	s := profileTestServer(t, cfg, stub)
	s.affinity = newAffinityState()
	s.affinity.busySlots = func(string) []router.Slot { return nil }
	return s, calls, slots
}

func ctxCall(s *Server, method, path, body string) (int, map[string]any) {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestSavedCtx_SaveFindsTheConversationsSlotAndRestoreSendsItBack(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ctx.json")
	s, calls, slots := ctxServer(t, "--slot-save-path /app/models/slot-cache", file)
	send(s, turn("sys", "Plan the projectX garage shelves"))               // slot 0
	send(s, turn("sys", "Write the trip notes"))                           // slot 1
	send(s, turn("sys", "Plan the projectX garage shelves", "ok", "more")) // slot 0

	code, out := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"projectX","match":"plan the projectx  GARAGE"}`)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "/slots/0?action=save ctx-projectX.bin", (*calls)[0])
	assert.EqualValues(t, 4096, out["context"].(map[string]any)["tokens"])

	// other chats push it out of slot 0
	send(s, turn("sys", "C"))
	send(s, turn("sys", "D"))
	send(s, turn("sys", "E"))

	// Argos restarted: the list comes back from the file
	savedContexts.Lock()
	savedContexts.mem = map[string]savedContext{}
	savedContexts.Unlock()
	code, out = ctxCall(s, http.MethodGet, "/api/ctx", "")
	require.Equal(t, http.StatusOK, code)
	list := out["contexts"].([]any)
	require.Len(t, list, 1)
	assert.Equal(t, true, list[0].(map[string]any)["fits"])

	code, out = ctxCall(s, http.MethodPost, "/api/ctx/restore", `{"name":"projectX"}`)
	require.Equal(t, http.StatusOK, code, out)
	restoredInto := int(out["slot"].(float64))
	assert.Equal(t, "/slots/"+itoa(restoredInto)+"?action=restore ctx-projectX.bin", (*calls)[1])

	// the conversation's next turn goes to the slot it was restored into
	send(s, turn("sys", "Plan the projectX garage shelves", "ok", "more", "ok", "next"))
	assert.Equal(t, restoredInto, (*slots)[len(*slots)-1])
}

func TestSavedCtx_WithoutMatchTheLastConversationAndOneSlotModels(t *testing.T) {
	s, calls, _ := ctxServer(t, "--slot-save-path /tmp", "")
	send(s, turn("sys", "A"))
	send(s, turn("sys", "B")) // slot 1, the latest
	code, out := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"last","model":"par"}`)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, "/slots/1?action=save ctx-last.bin", (*calls)[0])
	assert.Equal(t, false, out["kept"], "no savedContextsFile: in memory only")
}

func TestSavedCtx_Refusals(t *testing.T) {
	s, calls, _ := ctxServer(t, "--slot-save-path /tmp", "")
	code, _ := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"../etc/passwd"}`)
	assert.Equal(t, http.StatusBadRequest, code, "names never reach the file system as paths")

	code, out := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"x","match":"never said"}`)
	assert.Equal(t, http.StatusNotFound, code, out)

	// a model without --slot-save-path is not even watched
	send(s, strings.Replace(turn("sys", "on plain"), `"model":"par"`, `"model":"plain"`, 1))
	code, _ = ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"x","model":"plain","slot":0}`)
	assert.Equal(t, http.StatusConflict, code)

	// a busy slot is not saved mid-answer
	send(s, turn("sys", "A"))
	s.affinity.busySlots = func(string) []router.Slot { return []router.Slot{{ID: 0}} }
	code, _ = ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"x","match":"A"}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Empty(t, *calls)
}

func TestSavedCtx_NotRestoredWhenTheCacheWouldNotFit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ctx.json")
	s, calls, _ := ctxServer(t, "--slot-save-path /tmp", file)
	send(s, turn("sys", "A"))
	code, _ := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"a","match":"A"}`)
	require.Equal(t, http.StatusOK, code)
	mc := s.cfg.Models["par"]
	mc.Cmd = strings.Replace(mc.Cmd, "-c 65536", "-c 131072", 1)
	s.cfg.Models["par"] = mc
	code, out := ctxCall(s, http.MethodPost, "/api/ctx/restore", `{"name":"a"}`)
	assert.Equal(t, http.StatusConflict, code, out)
	assert.Len(t, *calls, 1, "only the save")

	code, _ = ctxCall(s, http.MethodDelete, "/api/ctx/a", "")
	assert.Equal(t, http.StatusOK, code)
	_, out = ctxCall(s, http.MethodGet, "/api/ctx", "")
	assert.Empty(t, out["contexts"])
}

func TestSavedCtx_ShortStartsOnlyMatchWhole(t *testing.T) {
	assert.True(t, sameStart("hi", "hi"))
	assert.True(t, sameStart("[from studio] hi", "hi"), "a client may wrap it")
	assert.False(t, sameStart("hide the shelves plan for later please", "hi"))
	assert.False(t, sameStart("hi", "hide the shelves plan for later please"))
	assert.True(t, sameStart("context: plan the projectx garage shelves today", "plan the projectx garage shelves"))
}

func TestSavedCtx_FirstUserText(t *testing.T) {
	assert.Equal(t, "first", firstUserText([]byte(`{"messages":[{"role":"system","content":"s"},{"role":"user","content":"first"},{"role":"user","content":"second"}]}`)))
	assert.Equal(t, "hi\nthere", firstUserText([]byte(`{"messages":[{"role":"user","content":[{"type":"text","text":"hi"},{"type":"text","text":"there"}]}]}`)))
	assert.Equal(t, "p", firstUserText([]byte(`{"prompt":"p"}`)))
}

func TestSavedCtx_AutomaticSavesSkipShortAndUnchangedChats(t *testing.T) {
	s, calls, _ := ctxServer(t, "--slot-save-path /tmp", "")
	send(s, turn("sys", "a long chat about the garage shelves")) // slot 0, 4096 tokens
	send(s, turn("sys", "a short chat about the weather today")) // slot 1, 300 tokens
	_, out := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"auto-short","match":"a short chat about the weather today","min_tokens":1000}`)
	assert.Contains(t, out["skipped"], "only 300 tokens")
	_, out = ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"auto-long","chat":"c1","match":"a long chat about the garage shelves","min_tokens":1000}`)
	assert.Nil(t, out["skipped"])
	assert.Equal(t, "c1", out["context"].(map[string]any)["chat"])
	_, out = ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"auto-long","match":"a long chat about the garage shelves","min_tokens":1000}`)
	assert.Equal(t, "unchanged since the last save", out["skipped"])
	assert.Len(t, *calls, 1, "one real save")
}

func TestSavedCtx_RestoreIfNeededSkipsWhenASlotHoldsTheChat(t *testing.T) {
	s, calls, _ := ctxServer(t, "--slot-save-path /tmp", "")
	send(s, turn("sys", "Plan the projectX garage shelves"))
	code, _ := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"p","match":"Plan the projectX garage shelves"}`)
	require.Equal(t, http.StatusOK, code)
	_, out := ctxCall(s, http.MethodPost, "/api/ctx/restore", `{"name":"p","if_needed":true}`)
	assert.Equal(t, "a slot already holds this chat", out["skipped"])
	assert.Len(t, *calls, 1, "no restore")
	// the model restarted: Argos forgets what its slots held
	s.affinity.mu.Lock()
	s.affinity.seen = nil
	s.affinity.mu.Unlock()
	_, out = ctxCall(s, http.MethodPost, "/api/ctx/restore", `{"name":"p","if_needed":true}`)
	assert.Nil(t, out["skipped"])
	assert.Len(t, *calls, 2, "restored")
}

func TestSavedCtx_RestoreOfAStoppedModelWaitsForItsStart(t *testing.T) {
	s, calls, _ := ctxServer(t, "--slot-save-path /tmp", "")
	send(s, turn("sys", "Plan the projectX garage shelves"))
	code, _ := ctxCall(s, http.MethodPost, "/api/ctx/save", `{"name":"p","match":"Plan the projectX garage shelves"}`)
	require.Equal(t, http.StatusOK, code)
	stub := s.local.(*stubRouter)
	stub.running = map[string]process.ProcessState{}
	t.Cleanup(func() {
		slotCache.Lock()
		delete(slotCache.pending, "par")
		slotCache.Unlock()
	})
	code, out := ctxCall(s, http.MethodPost, "/api/ctx/restore", `{"name":"p"}`)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, true, out["queued"])
	assert.Len(t, *calls, 1, "nothing loaded yet")
	// the model comes up: the ready hook loads it into slot 0
	restoreSlots("par", s.cfg.Models["par"].Proxy, s.cfg.Models["par"].Cmd)
	require.Len(t, *calls, 2)
	assert.Equal(t, "/slots/0?action=restore ctx-p.bin", (*calls)[1])
	assert.True(t, sharedAffinity.holds("par", "Plan the projectX garage shelves"))
}
