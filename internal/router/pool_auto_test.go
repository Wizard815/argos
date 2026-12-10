package router

import (
	"io"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/gpumem"
	"github.com/Wizard815/Argos/internal/logmon"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// freshSpeeds gives a test its own speed book.
func freshSpeeds(t *testing.T) {
	t.Helper()
	old := Speeds
	Speeds = &SpeedBook{tp: map[string]map[string]float64{}}
	t.Cleanup(func() { Speeds = old })
}

func autoPool(t *testing.T, sizes map[string]float64) *poolSwapper {
	t.Helper()
	p, _ := newNodePool(t, sizes,
		map[string]string{"small": "/app/models/small.gguf", "big": "/app/models/qwen/big.gguf"},
		map[string][]string{"small": {nodes.Auto}, "big": {nodes.Auto}})
	return p
}

func TestPool_AutoWithNoSpeedsTakesTheQuieterMachine(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"a": 10, "small": 6})
	start(p, "a")

	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "a"), "the main box runs a, pc2 runs nothing")
}

func TestPool_AutoWithNoSpeedsAndNothingRunningStaysHere(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"small": 6})

	assert.Equal(t, []string{"0"}, start(p, "small"), "a tie on load: the most free VRAM wins")
}

func TestPool_AutoPicksTheFasterMachine(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"small": 6})
	Speeds.Record("small", "pc2", 60)
	Speeds.Record("small", nodes.Local, 30)

	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}

func TestPool_AutoCloseSpeedsGoToTheQuieterMachine(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"a": 10, "small": 6})
	Speeds.Record("small", "pc2", 40)
	Speeds.Record("small", nodes.Local, 43) // within 10%
	start(p, "a")

	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "a"))
}

func TestPool_AutoBusyMachineSharesItsSpeed(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"a": 10, "small": 6})
	Speeds.Record("small", nodes.Local, 50)
	Speeds.Record("small", "pc2", 30)
	start(p, "a")
	p.OnServeStart("a")
	p.OnServeStart("a") // two answers on the main box: 50/3 each

	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "a"))
}

func TestPool_AutoUntriedMachineCountsAsTheMiddle(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"small": 6})
	Speeds.Record("small", "pc2", 30) // the main box never ran it

	assert.Equal(t, []string{"0"}, start(p, "small"), "an even guess, then the most free VRAM")
}

func TestPool_AutoSkipsAMachineItDoesNotFit(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"big": 22})
	Speeds.Record("big", "pc2", 99)

	assert.Equal(t, []string{"0"}, start(p, "big"), "22 GiB do not fit on pc2's 15")
}

func TestPool_AutoUsesANodeInsteadOfEvicting(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"a": 30, "b": 30, "small": 6})
	Speeds.Record("small", nodes.Local, 90)
	start(p, "a")
	start(p, "b", "a")

	assert.Empty(t, p.EvictionFor("small", []string{"a", "b"}), "pc2 has room: nothing is unloaded")
	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "a", "b"))
}

func TestPool_AutoDefaultPickAppliesToModelsWithNoList(t *testing.T) {
	freshSpeeds(t)
	p, reg := newNodePool(t, map[string]float64{"a": 10, "small": 6},
		map[string]string{"small": "/app/models/small.gguf"}, nil)
	require.NoError(t, reg.SetDefaultPick([]string{"auto"}))
	start(p, "a")

	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "a"))

	require.NoError(t, reg.SetPref("small", []string{"local"}))
	assert.Equal(t, []string{"1"}, start(p, "small", "a"), "its own pick wins over the default")
}

func TestPool_AutoModelsAreNotSentHomeward(t *testing.T) {
	freshSpeeds(t)
	p := autoPool(t, map[string]float64{"small": 6})
	start(p, "small")

	assert.Empty(t, p.homeward("pc2", []string{"small"}))
}

func TestPool_SpeedBookAveragesAnswers(t *testing.T) {
	b := &SpeedBook{tp: map[string]map[string]float64{}}
	b.Record("m", "pc2", 10)
	b.Record("m", "pc2", 20)
	v, ok := b.Get("m", "pc2")
	require.True(t, ok)
	assert.InDelta(t, 13, v, 0.01)
	_, ok = b.Get("m", "local")
	assert.False(t, ok)
	b.Record("m", "", 5)
	b.Record("m", "local", 0)
	assert.Len(t, b.All()["m"], 1, "no machine or no speed: not filed")
	assert.Equal(t, "pc2", MachineOf([]string{"pc2:0"}))
	assert.Equal(t, nodes.Local, MachineOf([]string{"1"}))
	assert.Equal(t, "", MachineOf(nil))
}

func TestPool_AutoDefaultPickBeatsTheConfigDefault(t *testing.T) {
	freshSpeeds(t)
	conf := config.Config{Models: map[string]config.ModelConfig{"small": {Cmd: "llama-server -m /app/models/small.gguf"}, "own": {Cmd: "llama-server -m /app/models/own.gguf"}}}
	conf.Routing.Router.Settings.Pool.Nodes.Default = []string{"local"}
	conf.Routing.Router.Settings.Pool.Nodes.Models = map[string][]string{"own": {"pc2"}}
	p := newPoolSwapper(conf, logmon.NewWriter(io.Discard), func() ([]gpumem.Card, string) { return nil, "" })
	reg := nodes.NewRegistry()
	p.nodes = reg
	require.NoError(t, reg.SetDefaultPick([]string{nodes.Auto}))

	assert.True(t, p.isAuto("small"), "no list of its own: the Cluster default")
	assert.False(t, p.isAuto("own"), "its own config list wins")
	require.NoError(t, reg.SetDefaultPick(nil))
	assert.Equal(t, []string{"local"}, p.pickFor("small"), "back to the config default")
}
