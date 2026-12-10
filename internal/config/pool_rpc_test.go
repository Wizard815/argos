package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const poolRPCYAML = `
models:
  qwen-big:
    cmd: llama-server --port ${PORT} -m /models/big.gguf
    aliases: [big]
  small:
    cmd: llama-server --port ${PORT} -m /models/small.gguf
routing:
  router:
    use: pool
    settings:
      pool:
        cards: [32, 32]
        rpc:
          workers:
            p4: 127.0.0.1:50053
            pc2-mi50:
              address: 192.168.20.6:50052
              gib: 15
          models:
            big: [pc2-mi50, p4, pc2/50054]
`

func TestConfig_PoolRPC(t *testing.T) {
	cfg, err := LoadConfigFromReader(strings.NewReader(poolRPCYAML))
	require.NoError(t, err)
	rc := cfg.Routing.Router.Settings.Pool.RPC
	assert.Equal(t, RPCWorkerConfig{Address: "127.0.0.1:50053"}, rc.Workers["p4"], "a bare address is the whole worker")
	assert.Equal(t, RPCWorkerConfig{Address: "192.168.20.6:50052", GiB: 15}, rc.Workers["pc2-mi50"])
	assert.Equal(t, []string{"pc2-mi50", "p4", "pc2/50054"}, rc.Models["qwen-big"], "aliases resolve to the model")
	assert.Equal(t, 15.0, cfg.Routing.Router.Settings.Pool.RPCGiBFor("qwen-big"), "only workers with a gib count")
	assert.Zero(t, cfg.Routing.Router.Settings.Pool.RPCGiBFor("small"))
}

func TestConfig_PoolRPCRejectsMistakes(t *testing.T) {
	for _, tc := range []struct{ from, to, want string }{
		{"127.0.0.1:50053", "127.0.0.1", "must be host:port"},
		{"127.0.0.1:50053", "127.0.0.1:99999", "not a port number"},
		{"gib: 15", "gib: -1", "gib must be >= 0"},
		{"pc2/50054]", "nowhere]", "is not in rpc.workers"},
		{"big: [pc2-mi50", "nope: [pc2-mi50", "unknown model"},
	} {
		_, err := LoadConfigFromReader(strings.NewReader(strings.Replace(poolRPCYAML, tc.from, tc.to, 1)))
		assert.ErrorContains(t, err, tc.want, tc.to)
	}
}
