package router

import (
	"testing"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPool_RunsOnNamesThePC(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"small": 6, "other": 6},
		map[string]string{"small": "/app/models/small.gguf", "other": "/app/models/other.gguf"},
		map[string][]string{"small": {"pc2"}})
	assert.Equal(t, "pc2", p.runsOn("small"))
	assert.Equal(t, "", p.runsOn("other"), "no pick: this PC")

	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", Host: "Desktop"}))
	assert.Equal(t, "Desktop", p.runsOn("small"), "the PC as the node names it")
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", Host: "0123456789ab"}))
	assert.Equal(t, "pc2", p.runsOn("small"), "a container id is no name")

	for _, pick := range [][]string{{"auto"}, {"*"}, {"pc2", "local"}} {
		require.NoError(t, reg.SetPref("other", pick))
		assert.Equal(t, AnyPC, p.runsOn("other"), "%v", pick)
	}
	require.NoError(t, reg.SetPref("other", []string{"pc2:0"}))
	assert.Equal(t, "pc2", p.runsOn("other"), "one card on it")
	require.NoError(t, reg.SetPref("other", nil))
	require.NoError(t, reg.SetDefaultPick([]string{"auto"}))
	assert.Equal(t, AnyPC, p.runsOn("other"), "the default for profiles")
	assert.Equal(t, "pc2", p.runsOn("small"), "its own list wins")

	p.launcher = map[string]string{"other": "pc2"}
	assert.Equal(t, "pc2", p.runsOn("other"), "started there over SSH")
	p.launcher["other"] = "elsewhere"
	assert.Equal(t, "", p.runsOn("other"))
}
