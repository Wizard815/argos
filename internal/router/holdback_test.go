package router

import (
	"testing"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pc2 first by priority, as "codebox first, RaidLab when it can't"
func heatPool(t *testing.T, pc2Temp float64, pc2CPU float64) *poolSwapper {
	t.Helper()
	freshSpeeds(t)
	p, reg := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {nodes.Auto}})
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", ReserveGiB: 1,
		GPUs:   []nodes.GPU{{ID: "0", TotalGiB: 16, UsedGiB: 0.3, TempC: pc2Temp}},
		Files:  []nodes.File{{Path: "small.gguf", Bytes: 4 << 30}},
		System: &nodes.System{CPUPercent: pc2CPU, RAMTotalGiB: 64, RAMUsedGiB: 8}}))
	require.NoError(t, reg.SetPriority(map[string]int{"pc2": 2}))
	p.holdBack, p.holdTemp, p.holdCPU, p.holdRAM = true, 80, 90, 92
	return p
}

func TestHoldBack_CoolPriorityPCWins(t *testing.T) {
	p := heatPool(t, 55, 20)
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}

func TestHoldBack_HotPCGoesToTheNext(t *testing.T) {
	p := heatPool(t, 84, 20)
	assert.Equal(t, []string{"0"}, start(p, "small"), "pc2's card is at 84°C: this machine takes it")
}

func TestHoldBack_BusyCPUGoesToTheNext(t *testing.T) {
	p := heatPool(t, 50, 97)
	assert.Equal(t, []string{"0"}, start(p, "small"))
}

func TestHoldBack_HotLocalToo(t *testing.T) {
	p := heatPool(t, 84, 20)
	old := readLocalHeat
	readLocalHeat = func() LocalHeat { return LocalHeat{TempC: map[string]float64{"0": 86, "1": 86}} }
	t.Cleanup(func() { readLocalHeat = old })
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"), "every PC is hot: priority decides again")
}

func TestHoldBack_OffIgnoresHeat(t *testing.T) {
	p := heatPool(t, 95, 99)
	p.holdBack = false
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}

func TestAuto_SpreadModelStaysOnThisMachine(t *testing.T) {
	p := heatPool(t, 50, 10)
	p.spread["small"] = true
	assert.Equal(t, []string{nodes.Local}, p.autoMachines("small"), "a model spread over the MI50s is this machine's")
}

func TestAuto_RetryNeverGoesToAPCTooSmall(t *testing.T) {
	p := heatPool(t, 50, 10)
	p.sizes["small"] = 20 // pc2's one 15 GiB card cannot hold it
	p.loadFailed("small", nodes.Local, assert.AnError)
	assert.False(t, p.RetryElsewhere("small"), "no other PC can hold it: no retry")
	assert.False(t, p.canHold("small", "pc2"))
	assert.True(t, p.canHold("small", nodes.Local))
}
