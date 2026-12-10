package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNode_ParseRPC(t *testing.T) {
	specs, err := parseRPC("50052, 50053=CUDA0, 50054=ROCm0+ROCm1")
	require.NoError(t, err)
	assert.Equal(t, []rpcSpec{{port: 50052}, {port: 50053, device: "CUDA0"}, {port: 50054, device: "ROCm0,ROCm1"}}, specs)

	none, err := parseRPC("")
	require.NoError(t, err)
	assert.Empty(t, none)

	for _, bad := range []string{"rpc", "50052,50052", "70000", "50052=ROCm0;rm"} {
		_, err := parseRPC(bad)
		assert.Error(t, err, bad)
	}
}

func TestNode_RPCArgs(t *testing.T) {
	s := settings{rpcHost: "0.0.0.0", rpcCache: true}
	assert.Equal(t, []string{"-H", "0.0.0.0", "-p", "50053", "-d", "CUDA0", "-c"}, s.rpcArgs(rpcSpec{port: 50053, device: "CUDA0"}))
	s.rpcCache = false
	assert.Equal(t, []string{"-H", "0.0.0.0", "-p", "50052"}, s.rpcArgs(rpcSpec{port: 50052}))
}
