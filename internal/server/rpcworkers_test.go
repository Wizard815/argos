package server

import (
	"errors"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rpcServer is a test server whose pool gives "big" three rpc workers.
func rpcServer(t *testing.T, up map[string]bool) *Server {
	t.Helper()
	old := rpcDial
	rpcDial = func(addr string) error {
		if up[addr] {
			return nil
		}
		return errors.New("connection refused")
	}
	t.Cleanup(func() { rpcDial = old })
	reg := useNodes(t, "secret")
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://192.168.20.6:8089",
		RPC: []nodes.RPCServer{{Port: 50052, Running: true}}}))

	var cfg config.Config
	cfg.Routing.Router.Use = "pool"
	cfg.Routing.Router.Settings.Pool.RPC = config.PoolRPCConfig{
		Workers: map[string]config.RPCWorkerConfig{"p4": {Address: "127.0.0.1:50053"}, "t400": {Address: "192.168.20.6:50054"}},
		Models:  map[string][]string{"big": {"pc2/50052", "p4", "t400"}},
	}
	return newTestServerWithConfig(cfg, &stubRouter{})
}

func TestServer_LaunchArgsAddsRPC(t *testing.T) {
	s := rpcServer(t, map[string]bool{"192.168.20.6:50052": true, "127.0.0.1:50053": true})
	argv := []string{"llama-server", "-m", "/models/big.gguf"}

	got := s.launchArgs("big", argv, nil)
	assert.Equal(t, []string{"llama-server", "-m", "/models/big.gguf", "--rpc", "192.168.20.6:50052,127.0.0.1:50053"}, got,
		"node workers resolve through the node, and t400 is left out because it does not answer")
	assert.Len(t, argv, 3, "the configured command is not changed")

	assert.Nil(t, s.launchArgs("small", argv, nil), "a model without workers is left alone")
	assert.Nil(t, s.launchArgs("big", append(argv, "--rpc", "1.2.3.4:5"), nil), "a hand-written --rpc wins")
	assert.Nil(t, s.launchArgs("big", argv, []string{process.NodeEnv + "=pc2"}), "a model placed on a node runs without them")
}

func TestServer_LaunchArgsNoWorkerUp(t *testing.T) {
	s := rpcServer(t, nil)
	assert.Nil(t, s.launchArgs("big", []string{"llama-server"}, nil), "it starts on this machine's devices only")
}

func TestServer_LaunchArgsOnlyWithThePool(t *testing.T) {
	s := rpcServer(t, map[string]bool{"127.0.0.1:50053": true})
	s.cfg.Routing.Router.Use = "group"
	assert.Nil(t, s.launchArgs("big", []string{"llama-server"}, nil))
}

func TestServer_RPCWorkersView(t *testing.T) {
	rpcProbes = &rpcProbeCache{seen: map[string]rpcProbe{}}
	s := rpcServer(t, map[string]bool{"192.168.20.6:50052": true})
	got := s.rpcWorkers(nodes.Default.List())
	require.Len(t, got, 3)
	assert.Equal(t, "p4", got[0].Name)
	assert.False(t, got[0].Reachable)
	assert.Equal(t, []string{"big"}, got[0].Models)
	assert.Equal(t, "pc2/50052", got[1].Name)
	assert.Equal(t, "pc2", got[1].Source)
	assert.Equal(t, "192.168.20.6:50052", got[1].Address)
	assert.True(t, got[1].Reachable)
	assert.Equal(t, "config", got[2].Source)
}
