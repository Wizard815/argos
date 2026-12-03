package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const poolNodesYAML = `
models:
  qwen-small:
    cmd: llama-server --port ${PORT} -m /models/small.gguf
    aliases: [small]
  big:
    cmd: llama-server --port ${PORT} -m /models/big.gguf
routing:
  router:
    use: pool
    settings:
      pool:
        cards: [32, 32]
        nodes:
          default: [local]
          models:
            small: [pc2, local]
`

func TestConfig_PoolNodes(t *testing.T) {
	cfg, err := LoadConfigFromReader(strings.NewReader(poolNodesYAML))
	require.NoError(t, err)
	pc := cfg.Routing.Router.Settings.Pool
	assert.Equal(t, []string{"pc2", "local"}, pc.MachinesFor("qwen-small"), "aliases resolve to the model")
	assert.Equal(t, []string{"local"}, pc.MachinesFor("big"))
}

func TestConfig_PoolNodesDefaultsToThisMachine(t *testing.T) {
	cfg, err := LoadConfigFromReader(strings.NewReader(strings.Replace(poolNodesYAML, "default: [local]", "default: []", 1)))
	require.NoError(t, err)
	assert.Equal(t, []string{"local"}, cfg.Routing.Router.Settings.Pool.MachinesFor("big"))
}

func TestConfig_PoolNodesRejectsBadNames(t *testing.T) {
	_, err := LoadConfigFromReader(strings.NewReader(strings.Replace(poolNodesYAML, "[pc2, local]", "[PC 2]", 1)))
	assert.ErrorContains(t, err, "is not a machine")
	_, err = LoadConfigFromReader(strings.NewReader(strings.Replace(poolNodesYAML, "small: [pc2", "nope: [pc2", 1)))
	assert.ErrorContains(t, err, "unknown model")
}
