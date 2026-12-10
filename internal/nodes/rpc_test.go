package nodes

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegistry_RPCAddress(t *testing.T) {
	r := NewRegistry()
	require.NoError(t, r.Update(Info{Name: "pc2", URL: "http://192.168.20.6:8089",
		RPC: []RPCServer{{Port: 50052, Device: "ROCm0", Running: true}, {Port: 50053, Problem: "exit status 1"}}}))

	addr, err := r.RPCAddress("pc2/50052")
	require.NoError(t, err)
	assert.Equal(t, "192.168.20.6:50052", addr, "the node's host and the rpc-server's port")

	_, err = r.RPCAddress("pc2/50053")
	assert.ErrorContains(t, err, "exit status 1", "a stopped rpc-server says why")
	_, err = r.RPCAddress("pc2/50099")
	assert.ErrorContains(t, err, "ARGOS_NODE_RPC")
	_, err = r.RPCAddress("pc3/50052")
	assert.ErrorContains(t, err, "has not connected")

	require.NoError(t, r.SetDisabled("pc2", true))
	_, err = r.RPCAddress("pc2/50052")
	assert.ErrorContains(t, err, "switched off")
}
