package nodes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNodes_ApplyFlags(t *testing.T) {
	cmd := strings.Fields("llama-server -m /m/q.gguf --port 5800 -ncmoe 17 -ngl 99 --mlock -ub=512 --seed -1")
	got := ApplyFlags(cmd, strings.Fields("--n-cpu-moe 23 --no-mmproj-offload !--mlock --ubatch-size 256"))
	assert.Equal(t, "llama-server -m /m/q.gguf --port 5800 --n-cpu-moe 23 -ngl 99 --ubatch-size 256 --seed -1 --no-mmproj-offload", strings.Join(got, " "))
	assert.Equal(t, cmd, ApplyFlags(cmd, nil))
	assert.Equal(t, "x --mmproj-offload", strings.Join(ApplyFlags(strings.Fields("x --no-mmproj-offload"), []string{"--mmproj-offload"}), " "),
		"a flag and its --no- form replace each other")

	assert.NoError(t, CheckOverride(strings.Fields("--n-cpu-moe 23 !--mlock")))
	for _, bad := range []string{"n-cpu-moe 23", "-m /m/other.gguf", "--port=1", "--mmproj x.gguf", "!--lora"} {
		assert.Error(t, CheckOverride(strings.Fields(bad)), bad)
	}
}

func TestNodes_ModelFilesAndCopyName(t *testing.T) {
	argv := strings.Fields("llama-server --mmproj /app/models/q/mmproj.gguf -m /app/models/q/big-00001-of-00002.gguf --lora-scaled /app/models/loras/a.gguf:0.5 --chat-template-file t.jinja")
	assert.Equal(t, []string{"/app/models/q/big-00001-of-00002.gguf", "/app/models/q/mmproj.gguf",
		"/app/models/q/big-00002-of-00002.gguf", "/app/models/loras/a.gguf"}, ModelFiles(argv))

	assert.Equal(t, "q/x.gguf", CopyName("/app/models/q/x.gguf"))
	assert.Equal(t, "x.gguf", CopyName("/models/x.gguf"))
	assert.Equal(t, "c/x.gguf", CopyName("/a/b/c/x.gguf"))
}

func TestNodes_CopyPlan(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, n int) string {
		p := filepath.Join(dir, "models", name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, make([]byte, n), 0o644))
		return p
	}
	model, proj := write("q/m.gguf", 100), write("q/mmproj-F16.gguf", 50)
	argv := []string{"llama-server", "-m", model, "--mmproj", proj}

	r := NewRegistry()
	prefs := filepath.Join(dir, "nodes.json")
	require.NoError(t, r.LoadPrefs(prefs))
	info := Info{Name: "pc2", URL: "http://10.0.0.2:8089", Copy: true, System: &System{DiskFreeGiB: 100},
		// another model's projector of the same name, and another size
		Files: []File{{Path: "q/m.gguf", Bytes: 100}, {Path: "other/mmproj-F16.gguf", Bytes: 70}}}
	require.NoError(t, r.Update(info))

	items, ok := r.CopyPlan("pc2", argv)
	assert.False(t, ok, "copying is off")
	assert.Empty(t, items)

	require.NoError(t, r.SetCopy(true))
	items, ok = r.CopyPlan("pc2", argv)
	require.True(t, ok)
	require.Len(t, items, 1)
	assert.Equal(t, "q/mmproj-F16.gguf", items[0].Dest, "only the projector is missing")

	for name, change := range map[string]func(*Info){
		"takes no files": func(i *Info) { i.Copy = false },
		"disk full":      func(i *Info) { i.System = &System{DiskFreeGiB: 1} },
	} {
		bad := info
		change(&bad)
		require.NoError(t, r.Update(bad))
		_, ok = r.CopyPlan("pc2", argv)
		assert.False(t, ok, name)
	}

	require.NoError(t, r.Update(info))
	_, ok = r.CopyPlan("pc2", []string{"llama-server", "-m", "/nowhere/gone.gguf"})
	assert.False(t, ok, "nothing has the model")

	require.NoError(t, r.SetPC("q", "pc2", PCSettings{Flags: "--n-cpu-moe 23", VRAMGiB: 14.9}))
	assert.Error(t, r.SetPC("q", "pc2", PCSettings{Flags: "-m x.gguf"}))
	again := NewRegistry()
	require.NoError(t, again.LoadPrefs(prefs))
	assert.True(t, again.CopyOn(), "saved")
	assert.Equal(t, 14.9, again.PC("q", "pc2").VRAMGiB)
	assert.Equal(t, "--n-cpu-moe 23", again.PC("q--mm1", "pc2").Flags, "a spread copy follows its model")
	require.NoError(t, again.SetPC("q", "pc2", PCSettings{}))
	assert.Empty(t, again.PCAll("q"))
}
