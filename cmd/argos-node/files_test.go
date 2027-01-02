package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fileNode is a node with its own models folder, reachable and known to reg.
func fileNode(t *testing.T, reg *nodes.Registry, name string) (*agent, *httptest.Server, func()) {
	t.Helper()
	a := newAgent(settings{name: name, token: "tok", models: []string{t.TempDir()}})
	a.gpus = func() []nodes.GPU { return nil }
	srv := httptest.NewServer(a.handler())
	t.Cleanup(srv.Close)
	report := func() {
		a.rescan(true)
		info := a.info()
		info.URL = srv.URL
		info.System = &nodes.System{DiskFreeGiB: 100}
		require.NoError(t, reg.Update(info))
	}
	report()
	return a, srv, report
}

func TestNode_CopiesMissingModelFiles(t *testing.T) {
	reg := nodes.NewRegistry()
	reg.SetToken("tok")
	require.NoError(t, reg.SetCopy(true))
	pc2, _, _ := fileNode(t, reg, "pc2")
	pc3, _, report3 := fileNode(t, reg, "pc3")

	// one file is on this machine, one only on pc3
	here := filepath.Join(t.TempDir(), "models", "q", "m.gguf")
	require.NoError(t, os.MkdirAll(filepath.Dir(here), 0o755))
	require.NoError(t, os.WriteFile(here, []byte("the model"), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(pc3.s.models[0], "q"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pc3.s.models[0], "q", "mmproj.gguf"), []byte("eyes"), 0o644))
	report3()
	argv := []string{"llama-server", "-m", here, "--mmproj", "/app/models/q/mmproj.gguf"}

	items, ok := reg.CopyPlan("pc2", argv)
	require.True(t, ok)
	require.Len(t, items, 2)
	var said []string
	require.NoError(t, reg.Copy(context.Background(), "pc2", items, func(s string) { said = append(said, s) }))

	for file, want := range map[string]string{"q/m.gguf": "the model", "q/mmproj.gguf": "eyes"} {
		got, err := os.ReadFile(filepath.Join(pc2.s.models[0], file))
		require.NoError(t, err)
		assert.Equal(t, want, string(got))
	}
	assert.Contains(t, strings.Join(said, "\n"), "from pc3 to node pc2")
	items, ok = reg.CopyPlan("pc2", argv)
	assert.True(t, ok)
	assert.Empty(t, items, "nothing left to copy, before pc2 reports again")
}

func TestNode_FileRefusals(t *testing.T) {
	reg := nodes.NewRegistry()
	a, srv, _ := fileNode(t, reg, "pc2")
	require.NoError(t, os.WriteFile(filepath.Join(a.s.models[0], "have.gguf"), []byte("mine"), 0o644))

	put := func(path, body, token string) int {
		req, err := http.NewRequest(http.MethodPut, srv.URL+"/node/file?path="+path, strings.NewReader(body))
		require.NoError(t, err)
		req.Header.Set("X-Argos-Node-Token", token)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		return resp.StatusCode
	}
	assert.Equal(t, http.StatusUnauthorized, put("x.gguf", "data", "wrong"))
	assert.Equal(t, http.StatusBadRequest, put("../x.gguf", "data", "tok"))
	assert.Equal(t, http.StatusBadRequest, put("/etc/x.gguf", "data", "tok"))
	assert.Equal(t, http.StatusBadRequest, put("x.sh", "data", "tok"))
	assert.Equal(t, http.StatusConflict, put("have.gguf", "someone else's", "tok"), "never overwritten")
	got, err := os.ReadFile(filepath.Join(a.s.models[0], "have.gguf"))
	require.NoError(t, err)
	assert.Equal(t, "mine", string(got))

	a.s.noCopy = true
	assert.Equal(t, http.StatusForbidden, put("x.gguf", "data", "tok"))
	assert.False(t, a.info().Copy)
}
