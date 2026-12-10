package server

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_NodeOnlyModelsAreScanned(t *testing.T) {
	reg := useNodes(t, "secret")
	nodeFilesSeen.Lock()
	nodeFilesSeen.sig = ""
	nodeFilesSeen.Unlock()
	dir := t.TempDir()
	models := filepath.Join(dir, "models")
	require.NoError(t, os.MkdirAll(models, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(models, "shared.gguf"), []byte("x"), 0o644))

	var cfg config.Config
	cfg.Routing.Router.Use = "pool"
	cfg.ModelScan = config.ModelScanConfig{Enabled: true, Dirs: []string{models},
		CmdTemplate: "llama-server -m ${MODEL_PATH} --port ${PORT}", OutputFile: filepath.Join(dir, "models.generated.yaml")}
	s := &Server{cfg: cfg}
	nodeFile := filepath.Join(dir, NodeModelsFile)

	_, _, err := s.runModelScan()
	require.NoError(t, err)
	assert.NoFileExists(t, nodeFile, "no node has reported: nothing to write")

	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089",
		Files: []nodes.File{{Path: "shared.gguf"}, {Path: "tiel/Tiel-Coder.gguf"}}}))
	wrote, _, err := s.runModelScan()
	require.NoError(t, err)
	assert.True(t, wrote)
	data, err := os.ReadFile(nodeFile)
	require.NoError(t, err)
	assert.Contains(t, string(data), "tiel-coder:")
	assert.Contains(t, string(data), "argos_nodes:")
	assert.NotContains(t, string(data), "shared:", "a file both machines have is the local model")

	// the merged config: the node-only model runs on pc2 by default
	merged, err := config.LoadConfigSources(writeMain(t, dir), dir)
	require.NoError(t, err)
	assert.Equal(t, []string{"pc2"}, merged.MachinesForModel("tiel-coder"))
	assert.Equal(t, []string{"local"}, merged.MachinesForModel("shared"))
}

// writeMain writes a main config with the pool router.
func writeMain(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(p, []byte("routing:\n  router:\n    use: pool\n    settings:\n      pool:\n        cards: [32]\n"), 0o644))
	return p
}
