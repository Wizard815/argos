package router

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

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

// splitPool is the main box (two 31 GiB cards) and pc2 (one 15 GiB card) that
// lends its GPU over RPC.
func splitPool(t *testing.T, sizes map[string]float64) (*poolSwapper, *nodes.Registry) {
	t.Helper()
	p, reg := newNodePool(t, sizes, map[string]string{"huge": "/app/models/huge.gguf", "a": "/app/models/a.gguf"}, nil)
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", ReserveGiB: 1, RPC: true,
		GPUs:  []nodes.GPU{{ID: "0", Name: "MI50", TotalGiB: 16}},
		Files: []nodes.File{{Path: "small.gguf", Bytes: 4 << 30}}}))
	require.NoError(t, reg.SetSplit("huge", []string{"local", "pc2"}))
	return p, reg
}

func TestPool_SplitModelSpansThisMachineAndTheNode(t *testing.T) {
	p, _ := splitPool(t, map[string]float64{"huge": 70})

	assert.Equal(t, []string{"0", "1", "pc2:0"}, start(p, "huge"), "70 GiB over 31+31+15")
	sh := p.shares["huge"]
	assert.InDelta(t, 70, sh["0"]+sh["1"]+sh["pc2:0"], 0.01)
	assert.Greater(t, sh["0"], sh["pc2:0"], "split by free memory: the bigger cards hold more")
	assert.Equal(t, nodes.Local, p.machineOf("huge"))
}

func TestPool_SplitModelCountsOnTheNodesCard(t *testing.T) {
	p, reg := splitPool(t, map[string]float64{"huge": 70, "a": 6})
	p.modelFile["a"] = "/app/models/small.gguf"
	require.NoError(t, reg.SetPref("a", []string{"pc2"}))
	start(p, "huge")

	assert.NotEmpty(t, p.EvictionFor("a", []string{"huge"}), "pc2's card is mostly held by huge's layers")
}

func TestPool_SplitWithoutRPCNodeRunsHere(t *testing.T) {
	p, reg := splitPool(t, map[string]float64{"huge": 50})
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", ReserveGiB: 1,
		GPUs: []nodes.GPU{{ID: "0", Name: "MI50", TotalGiB: 16}}}))

	assert.Equal(t, []string{"0", "1"}, start(p, "huge"), "pc2 has no rpc server: this machine's cards only")
	assert.Empty(t, p.shares["huge"])
}

func TestPool_SplitModelStrandedWhenItsNodeGoes(t *testing.T) {
	p, reg := splitPool(t, map[string]float64{"huge": 70})
	start(p, "huge")
	require.NoError(t, reg.SetDisabled("pc2", true))

	assert.Equal(t, []string{"huge"}, p.stranded([]string{"huge"}), "its layers on pc2 are gone")
}

func TestPool_FailedLoadTriesTheNextMachine(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})

	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
	p.OnSwapDone("small", time.Second, errors.New("out of memory"))
	assert.True(t, p.RetryElsewhere("small"), "this machine is next in its list")
	assert.False(t, p.RetryElsewhere("small"), "asked once per failure")
	assert.Equal(t, []string{"0"}, start(p, "small"), "pc2 is skipped for a while")

	p.OnSwapDone("small", time.Second, errors.New("out of memory"))
	assert.False(t, p.RetryElsewhere("small"), "both failed: the request gets the error")
}

func TestPool_FailedLoadIsForgottenAfterTheCooldown(t *testing.T) {
	p, now := newNodePoolClock(t)
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
	p.OnSwapDone("small", time.Second, errors.New("boom"))
	assert.Equal(t, []string{"0"}, start(p, "small"))
	p.OnSwapDone("small", time.Second, nil)

	*now = now.Add(failCooldown + time.Second)
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"), "pc2 is first in its list again")
}

func TestPool_CancelledLoadIsNotAFailure(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})
	start(p, "small")
	p.OnSwapDone("small", time.Second, context.Canceled)
	assert.False(t, p.RetryElsewhere("small"))
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}

func newNodePoolClock(t *testing.T) (*poolSwapper, *time.Time) {
	p, _ := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})
	now := time.Now()
	p.now = func() time.Time { return now }
	return p, &now
}

func TestPool_AutoPriorityGoesFirstWhenItFits(t *testing.T) {
	freshSpeeds(t)
	p, reg := newNodePool(t, map[string]float64{"small": 6, "big": 22},
		map[string]string{"small": "/app/models/small.gguf", "big": "/app/models/qwen/big.gguf"},
		map[string][]string{"small": {nodes.Auto}, "big": {nodes.Auto}})
	Speeds.Record("small", nodes.Local, 90)
	require.NoError(t, reg.SetPriority(map[string]int{"pc2": 1}))

	assert.Equal(t, []string{"pc2:0"}, start(p, "small"), "pc2 is ranked first, though this machine is faster")
	assert.Equal(t, []string{"0"}, start(p, "big", "small"), "big does not fit on pc2: the next rank takes it")

	require.NoError(t, reg.SetPriority(nil))
	Speeds.Record("small", "pc2", 30)
	assert.Equal(t, []string{"1"}, start(p, "small", "big"), "all neutral again: speed decides")
}
