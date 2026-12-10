package process

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestProcess_NodeRunWrapsANodePlacement(t *testing.T) {
	old := NodeRunner
	NodeRunner = "/app/bin/argos-node"
	defer func() { NodeRunner = old }()

	args := []string{"llama-server", "--port", "5800"}
	assert.Equal(t, args, nodeRunArgs(args, []string{"HIP_VISIBLE_DEVICES=0"}), "a local model runs as written")
	assert.Equal(t, []string{"/app/bin/argos-node", "run", "--", "llama-server", "--port", "5800"},
		nodeRunArgs(args, []string{"ARGOS_NODE=pc2", "HIP_VISIBLE_DEVICES=0"}))
	assert.Equal(t, args, nodeRunArgs(args, []string{"ARGOS_NODE=pc2", "ARGOS_NODE="}), "the last value counts")
	assert.Equal(t, []string{"/app/bin/argos-node", "split", "--", "llama-server", "--port", "5800"},
		nodeRunArgs(args, []string{`ARGOS_SPLIT=[{"node":"pc2"}]`, "HIP_VISIBLE_DEVICES=0,1"}), "split across PCs runs here through argos-node split")
}
