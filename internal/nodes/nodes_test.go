package nodes

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNodes_FindFileMatchesNameAndFolders(t *testing.T) {
	files := []File{{Path: "a/model.gguf", Bytes: 1}, {Path: "qwen/model.gguf", Bytes: 2}, {Path: "other.gguf", Bytes: 3}}
	f, ok := FindFile(files, "/app/models/qwen/model.gguf")
	require.True(t, ok)
	assert.Equal(t, int64(2), f.Bytes, "the copy in the same folder wins")
	_, ok = FindFile(files, "/app/models/missing.gguf")
	assert.False(t, ok)
}

func TestNodes_GoOfflineWithoutHeartbeats(t *testing.T) {
	r := NewRegistry()
	now := time.Now()
	r.SetClock(func() time.Time { return now })
	require.NoError(t, r.Update(Info{Name: "pc2", URL: "http://pc2:8089/", GPUs: []GPU{{TotalGiB: 16, UsedGiB: 2}}, ReserveGiB: 1}))
	cards := r.Cards()
	require.Len(t, cards, 1)
	assert.Equal(t, "pc2:0", cards[0].ID)
	assert.Equal(t, "http://pc2:8089", r.URL("pc2"))
	assert.Equal(t, map[string]float64{"pc2:0": 2}, r.LiveUsed())

	now = now.Add(OfflineAfter + time.Second)
	assert.Empty(t, r.Cards())
	assert.Empty(t, r.URL("pc2"))
	require.Len(t, r.List(), 1, "still listed, as offline")
	assert.False(t, r.List()[0].Online)
}

func TestNodes_RejectsBadNodes(t *testing.T) {
	r := NewRegistry()
	assert.Error(t, r.Update(Info{Name: "local", URL: "http://x"}))
	assert.Error(t, r.Update(Info{Name: "PC 2", URL: "http://x"}))
	assert.Error(t, r.Update(Info{Name: "pc2", URL: "ftp://x"}))
}

func TestNodes_TokenIsRequired(t *testing.T) {
	r := NewRegistry()
	r.SetToken("")
	assert.False(t, r.CheckToken(""))
	assert.False(t, r.CheckToken("x"))
	r.SetToken("s3cret")
	assert.False(t, r.CheckToken("s3cre"))
	assert.True(t, r.CheckToken("s3cret"))
}

func TestNodes_PicksAreSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	require.NoError(t, r.SetPref("qwen", []string{"PC2", "local", "pc2", "bad name"}))
	assert.Equal(t, []string{"pc2", "local"}, r.Pref("qwen"))
	assert.Error(t, r.SetPref("qwen", []string{"bad name"}))

	again := NewRegistry()
	require.NoError(t, again.LoadPrefs(path))
	assert.Equal(t, []string{"pc2", "local"}, again.Pref("qwen"))

	require.NoError(t, again.SetPref("qwen", nil))
	assert.Nil(t, again.Pref("qwen"))
	data, _ := os.ReadFile(path)
	assert.NotContains(t, string(data), "qwen")
}

func TestNodes_ExpandAny(t *testing.T) {
	r := NewRegistry()
	for _, n := range []string{"pc3", "pc2"} {
		require.NoError(t, r.Update(Info{Name: n, URL: "http://" + n}))
	}
	assert.Equal(t, []string{"local", "pc2", "pc3"}, r.Expand([]string{"local", "*"}))
	assert.Equal(t, []string{"pc3", "local", "pc2"}, r.Expand([]string{"pc3", "local", "*"}))
}

func TestNodes_SwitchedOffNodeIsSkippedAndSaved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	require.NoError(t, r.Update(Info{Name: "pc2", URL: "http://pc2:8089", GPUs: []GPU{{TotalGiB: 16}},
		Files: []File{{Path: "m.gguf", Bytes: 1}}}))
	require.NoError(t, r.SetDisabled("pc2", true))
	assert.Empty(t, r.Cards())
	assert.Empty(t, r.URL("pc2"))
	_, ok := r.HasFile("pc2", "/app/models/m.gguf")
	assert.False(t, ok)
	assert.Equal(t, []string{"local"}, r.Expand([]string{"local", Any}))
	require.Len(t, r.List(), 1)
	assert.True(t, r.List()[0].Online && r.List()[0].Disabled)

	again := NewRegistry()
	require.NoError(t, again.LoadPrefs(path))
	assert.True(t, again.Disabled("pc2"), "kept across a restart")
	require.NoError(t, again.SetDisabled("pc2", false))
	assert.False(t, again.Disabled("pc2"))
	assert.Error(t, again.SetDisabled("local", true))
}

func TestNodes_SpreadIsSavedAndLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	require.NoError(t, r.SetSpread("m", []string{"local", "pc2", "*"}, true))
	assert.Equal(t, map[string][]string{"m": {"local", "pc2"}}, r.Spread(), "* is not a machine to put a copy on")
	assert.Error(t, r.SetSpread("m", []string{"pc2"}, true))

	r2 := NewRegistry()
	require.NoError(t, r2.LoadPrefs(path))
	assert.Equal(t, map[string][]string{"m": {"local", "pc2"}}, r2.Spread())
	require.NoError(t, r2.SetPref("m", []string{"pc2"}))
	assert.Empty(t, r2.Spread())
}

func TestNodes_DefaultPickIsSavedAndLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	assert.Nil(t, r.DefaultPick())
	require.NoError(t, r.SetDefaultPick([]string{"AUTO"}))
	assert.Equal(t, []string{Auto}, r.DefaultPick())
	assert.Error(t, r.SetDefaultPick([]string{"no such!"}))

	r2 := NewRegistry()
	require.NoError(t, r2.LoadPrefs(path))
	assert.Equal(t, []string{Auto}, r2.DefaultPick())
	require.NoError(t, r2.SetDefaultPick(nil))
	assert.Nil(t, r2.DefaultPick())
}

func TestNodes_AutoAndDefaultCannotNameANode(t *testing.T) {
	assert.False(t, ValidName(Auto))
	assert.False(t, ValidName("default"))
	assert.Equal(t, []string{Auto, "pc2"}, CleanMachines([]string{"auto", "pc2"}))
	assert.Equal(t, []string{"pc2"}, SpreadMachines([]string{Auto, "pc2"}))
}

func TestNodes_SplitIsSavedAndLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	assert.Error(t, r.SetSplit("m", []string{"pc2", "pc3"}), "this machine runs llama-server: it must take part")
	assert.Error(t, r.SetSplit("m", []string{"local"}))
	require.NoError(t, r.SetSplit("m", []string{"pc2", "local", "*"}))
	assert.Equal(t, []string{"local", "pc2"}, r.Split("m"))

	r2 := NewRegistry()
	require.NoError(t, r2.LoadPrefs(path))
	assert.Equal(t, []string{"local", "pc2"}, r2.Split("m"))
	require.NoError(t, r2.SetSpread("m", []string{"local", "pc2"}, true))
	assert.Nil(t, r2.Split("m"), "spread and split are one or the other")
}

func TestNodes_PriorityIsSavedAndLoaded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nodes.json")
	r := NewRegistry()
	require.NoError(t, r.LoadPrefs(path))
	require.NoError(t, r.SetPriority(map[string]int{"pc2": 2, "local": 0, "PC3": -1}))
	assert.Equal(t, map[string]int{"pc2": 2, "pc3": -1}, r.Priority(), "0 is neutral and not kept")
	assert.Error(t, r.SetPriority(map[string]int{"pc2": 50}))
	assert.Error(t, r.SetPriority(map[string]int{"bad name!": 1}))

	r2 := NewRegistry()
	require.NoError(t, r2.LoadPrefs(path))
	assert.Equal(t, map[string]int{"pc2": 2, "pc3": -1}, r2.Priority())
}

func TestCleanMachines_TakesCards(t *testing.T) {
	got := CleanMachines([]string{"codebox:1", "Local:0+1", "codebox", "codebox:x", "auto:1", "*:0", "codebox:1"})
	if want := []string{"codebox:1", "local:0+1", "codebox"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if m, cards := SplitMachine("codebox:0+1"); m != "codebox" || !slices.Equal(cards, []string{"0", "1"}) {
		t.Fatalf("split %q %v", m, cards)
	}
	if MachineEntry("codebox", []string{"0", "1"}) != "codebox:0+1" || MachineEntry("local", nil) != "local" {
		t.Fatal("MachineEntry")
	}
}
