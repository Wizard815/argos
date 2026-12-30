package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_SwapSaveRestoresAndRemoves(t *testing.T) {
	dir := t.TempDir()
	var actions []string
	llama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `[{"id":0,"n_prompt_tokens":5000},{"id":1,"n_prompt_tokens":0}]`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		action := r.URL.Query().Get("action")
		actions = append(actions, r.URL.Path+" "+action)
		if action == "save" {
			require.NoError(t, os.WriteFile(filepath.Join(dir, "argos-swap-dm-slot0.bin"), body, 0o600))
		}
		io.WriteString(w, `{}`)
	}))
	defer llama.Close()
	setSlotCacheLog(logmon.NewWriter(io.Discard))
	cmd := "llama-server -m /m.gguf --slot-save-path " + dir

	saveForSwap("swap-dm", llama.URL, cmd)
	file := filepath.Join(dir, "argos-swap-dm-slot0.bin")
	assert.FileExists(t, file)

	restoreSlots("swap-dm", llama.URL, cmd)
	assert.Equal(t, []string{"/slots/0 save", "/slots/0 restore"}, actions, "the empty slot is left alone")
	assert.NoFileExists(t, file)
	assert.False(t, strings.Contains(strings.Join(actions, " "), "/slots/1"))
}

type busyGPU struct {
	router.LocalRouter
	waits map[string]bool
}

func (b busyGPU) WouldWait(model, _ string, _ bool) bool { return b.waits[model] }

func TestServer_FailoverPassesOverAKeptGPU(t *testing.T) {
	s := &Server{local: busyGPU{waits: map[string]bool{"codebox": true}}}
	got := s.failoverOrder(newFailoverTracker(), []string{"codebox", "p4"}, "", false)
	assert.Equal(t, []string{"p4", "codebox"}, got)
}
