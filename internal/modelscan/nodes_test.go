package modelscan

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

func TestScanNodes_OnlyFilesThisMachineLacks(t *testing.T) {
	opts := Options{Dirs: []string{"/models"}, CmdTemplate: "llama-server --port ${PORT} -m ${MODEL_PATH}"}
	data, ids, err := ScanNodes(opts, []string{"qwen3-8b-q4_k_m"}, []NodeFile{
		{Node: "pc2", Path: "Qwen3-8B-Q4_K_M.gguf"},        // here too: one model, the local one
		{Node: "pc2", Path: "tiel/Tiel-Coder-Q8_0.gguf"},   // only on pc2
		{Node: "pc3", Path: "other/Tiel-Coder-Q8_0.gguf"},  // and on pc3
		{Node: "pc2", Path: "tiel/mmproj-Tiel-F16.gguf"},   // a helper, not a model
		{Node: "pc2", Path: "big/Big-00002-of-00003.gguf"}, // a tail shard
		{Node: "pc2", Path: "../etc/x.gguf"},               // outside the folder
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"tiel-coder-q8_0"}, ids)

	var out generatedFile
	require.NoError(t, yaml.Unmarshal(data, &out))
	m := out.Models["tiel-coder-q8_0"]
	assert.Equal(t, "llama-server --port ${PORT} -m /models/tiel/Tiel-Coder-Q8_0.gguf", m.Cmd)
	assert.Equal(t, true, m.Metadata[BaseModelKey])
	assert.Equal(t, []any{"pc2", "pc3"}, m.Metadata[NodesKey])
}

func TestScanNodes_NoFiles(t *testing.T) {
	data, ids, err := ScanNodes(Options{CmdTemplate: "x ${MODEL_PATH}"}, nil, nil)
	require.NoError(t, err)
	assert.Empty(t, ids)
	assert.True(t, strings.Contains(string(data), "models: {}"))
}
