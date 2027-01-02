package server

import (
	"io"
	"testing"

	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServer_LaunchArgsFollowThePC(t *testing.T) {
	useNodes(t, "tok")
	require.NoError(t, nodes.Default.SetPC("q", "pc2", nodes.PCSettings{Flags: "--n-cpu-moe 23 --no-mmproj-offload"}))
	s := &Server{proxylog: logmon.NewWriter(io.Discard)}
	argv := []string{"llama-server", "-m", "q.gguf", "--n-cpu-moe", "17"}

	assert.Equal(t, argv, s.launchArgs("q", argv, nil), "on this machine")
	assert.Equal(t, []string{"llama-server", "-m", "q.gguf", "--n-cpu-moe", "23", "--no-mmproj-offload"},
		s.launchArgs("q", argv, []string{process.NodeEnv + "=pc2"}))
}
