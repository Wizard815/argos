package nodes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNodes_OfflineSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	require.NoError(t, r.SetOffline("pc2", true, "  fan\nbroken "))
	require.NoError(t, r.SetOffline("0", true, ""))
	require.NoError(t, r.SetPriority(map[string]int{"pc2": 2}), "another save keeps it")

	fresh := NewRegistry()
	require.NoError(t, fresh.LoadPrefs(path))
	assert.Equal(t, map[string]string{"pc2": "fan broken", "0": ""}, fresh.Offline())
	assert.True(t, fresh.CardOffline("pc2:0"), "before the node has even connected")
	assert.True(t, fresh.CardOffline("0"))
	assert.False(t, fresh.CardOffline("1"))

	require.NoError(t, fresh.SetOffline("pc2", false, ""))
	data, _ := os.ReadFile(path)
	assert.NotContains(t, string(data), "fan broken")
}

func TestNodes_OfflineHidesOnlyThatCard(t *testing.T) {
	r := NewRegistry()
	require.NoError(t, r.Update(Info{Name: "pc2", URL: "http://10.0.0.6:8089", GPUs: []GPU{{ID: "0"}, {ID: "1"}}}))
	require.NoError(t, r.SetOffline("pc2:0", true, ""))
	require.Len(t, r.Cards(), 1)
	assert.Equal(t, "pc2:1", r.Cards()[0].ID)
	assert.Len(t, r.Online(), 1)
	require.NoError(t, r.SetOffline("pc2:1", true, ""))
	assert.Empty(t, r.Online())
	assert.Empty(t, r.URL("pc2"))
}

func TestNodes_OfflineTargets(t *testing.T) {
	for _, s := range []string{"pc2", "pc2:0", "0", "12"} {
		assert.True(t, ValidTarget(s), s)
	}
	for _, s := range []string{"", "local", "local:0", "auto", "pc2:", ":0", "a b", "pc2:0:1", "../x"} {
		assert.False(t, ValidTarget(s), s)
	}
}
