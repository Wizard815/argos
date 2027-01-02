package router

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router/scheduler"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newNodePool is the main box (two 31 GiB cards) plus a node "pc2" with one
// 15 GiB card that has small.gguf and big.gguf but not other.gguf.
func newNodePool(t *testing.T, sizes map[string]float64, files map[string]string, machines map[string][]string) (*poolSwapper, *nodes.Registry) {
	t.Helper()
	p, _ := newTestCardPool([]float64{31, 31}, sizes)
	reg := nodes.NewRegistry()
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", ReserveGiB: 1,
		GPUs:  []nodes.GPU{{ID: "0", Name: "MI50", TotalGiB: 16, UsedGiB: 0.3}},
		Files: []nodes.File{{Path: "small.gguf", Bytes: 4 << 30}, {Path: "qwen/big.gguf", Bytes: 20 << 30}}}))
	p.nodes = reg
	p.nodeReserve = true // these tests count the node's 1 GiB reserve
	p.modelFile = files
	p.machines = machines
	p.defMachines = []string{nodes.Local}
	return p, reg
}

func TestPool_NodeReserveIsOffWithThePoolReserve(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"small": 6}, nil, nil)
	p.nodeReserve = false
	for _, c := range p.allCards() {
		if c.node == "pc2" {
			assert.InDelta(t, 16.0, c.cap, 0.01, "the whole card: no reserve held back")
			assert.Zero(t, c.reserve)
		}
	}
}

func TestPool_NodeTakesAModelInsteadOfAnEviction(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"a": 30, "b": 30, "small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"local", "pc2"}})
	start(p, "a")
	start(p, "b", "a")

	assert.Empty(t, p.EvictionFor("small", []string{"a", "b"}), "the main box is full, pc2 has room")
	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "a", "b"))
}

func TestPool_NodeOrderIsFollowed(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})

	assert.Equal(t, []string{"pc2:0"}, start(p, "small"), "pc2 first even with the main box empty")
}

func TestPool_DefaultKeepsModelsOnThisMachine(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"a": 30, "b": 30, "small": 6},
		map[string]string{"small": "/app/models/small.gguf"}, nil)
	start(p, "a")
	start(p, "b", "a")

	assert.NotEmpty(t, p.EvictionFor("small", []string{"a", "b"}), "not opted in: the node is not used")
}

func TestPool_NodeWithoutTheFileIsSkipped(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"a": 30, "b": 30, "other": 6},
		map[string]string{"other": "/app/models/other.gguf"},
		map[string][]string{"other": {"local", "*"}})
	start(p, "a")
	start(p, "b", "a")

	assert.NotEmpty(t, p.EvictionFor("other", []string{"a", "b"}), "pc2 does not have other.gguf")
}

func TestPool_NodeTooSmallIsSkipped(t *testing.T) {
	// big.gguf is on pc2 (found in its qwen/ folder) but 22 GiB do not fit on 15
	p, _ := newNodePool(t, map[string]float64{"big": 22},
		map[string]string{"big": "/app/models/qwen/big.gguf"},
		map[string][]string{"big": {"pc2", "local"}})

	assert.Equal(t, []string{"0"}, start(p, "big"))
}

func TestPool_NodeOfflineFallsBackToThisMachine(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2"}})
	reg.SetClock(func() time.Time { return time.Now().Add(time.Minute) })

	assert.Equal(t, []string{"0"}, start(p, "small"), "pc2 is off: run it here rather than not at all")
}

func TestPool_NodePickWinsOverConfig(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"local"}})
	require.NoError(t, reg.SetPref("small", []string{"pc2"}))

	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}

func TestPool_NodeSizeFromItsFile(t *testing.T) {
	// no vram and no local file: the node's copy gives the size (4 GiB * 1.2 + 1)
	p, _ := newNodePool(t, map[string]float64{"small": 0},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2"}})

	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
	assert.InDelta(t, 5.8, p.usage("small", poolCard{id: "pc2:0", node: "pc2", cap: 15}), 0.01)
}

func TestPool_NodeModelsCountOnTheirOwnCards(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"s1": 8, "s2": 8},
		map[string]string{"s1": "/m/small.gguf", "s2": "/m/small.gguf"},
		map[string][]string{"s1": {"pc2"}, "s2": {"pc2", "local"}})
	start(p, "s1")

	// 8 + 8 > 15 on pc2: s2 goes to the main box, nothing is evicted
	assert.Empty(t, p.EvictionFor("s2", []string{"s1"}))
	assert.Equal(t, []string{"0"}, start(p, "s2", "s1"))
}

func TestPool_StatusListsNodeCards(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2"}})
	start(p, "small")
	st := p.status(map[string]process.ProcessState{"small": process.StateReady}, scheduler.Status{})

	require.Len(t, st.Cards, 3)
	assert.Equal(t, "pc2:0", st.Cards[2].ID)
	assert.Equal(t, "pc2", st.Cards[2].Node)
	assert.Equal(t, []string{"small"}, st.Cards[2].Models)
	assert.InDelta(t, 15, st.Cards[2].CapGiB, 0.01)
}

func TestPool_HomewardSendsIdleModelsBackToTheirNode(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"small": 6, "big": 20},
		map[string]string{"small": "/app/models/small.gguf", "big": "/app/models/qwen/big.gguf"},
		map[string][]string{"small": {"pc2", "local"}, "big": {"local", "pc2"}})
	off := time.Now().Add(time.Minute)
	reg.SetClock(func() time.Time { return off })
	assert.Equal(t, []string{"0"}, start(p, "small"), "pc2 is gone: small runs here")
	start(p, "big", "small")

	reg.SetClock(time.Now)
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", ReserveGiB: 1,
		GPUs:  []nodes.GPU{{ID: "0", Name: "MI50", TotalGiB: 16}},
		Files: []nodes.File{{Path: "small.gguf", Bytes: 4 << 30}, {Path: "qwen/big.gguf", Bytes: 20 << 30}}}))
	assert.Equal(t, []string{"small"}, p.homeward("pc2", []string{"small", "big"}), "big's first pick is this machine")
	assert.Empty(t, p.homeward("local", []string{"small", "big"}))

	p.OnServeStart("small")
	assert.Empty(t, p.homeward("pc2", []string{"small"}), "in use: left alone")
	p.OnServeDone("small")

	p.persistent["small"] = true
	assert.Empty(t, p.homeward("pc2", []string{"small"}), "persistent: left alone")
	p.persistent["small"] = false

	assert.Equal(t, []string{"pc2:0"}, start(p, "small", "big"), "unloaded, it loads on pc2 next time")
	assert.Empty(t, p.homeward("pc2", []string{"small", "big"}), "already home")
}

func TestPool_StrandedModelsOnAGoneNode(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"small": 6, "a": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
	start(p, "a", "small")
	assert.Empty(t, p.stranded([]string{"small", "a"}), "pc2 is answering")

	reg.SetClock(func() time.Time { return time.Now().Add(time.Minute) })
	assert.Equal(t, []string{"small"}, p.stranded([]string{"small", "a"}), "pc2 went quiet: small must move")

	reg.SetClock(time.Now)
	require.NoError(t, reg.SetDisabled("pc2", true))
	assert.Equal(t, []string{"small"}, p.stranded([]string{"small", "a"}), "switched off")
	assert.Empty(t, p.stranded([]string{"a"}), "not running: nothing to stop")
}

func TestPool_NodeOnlyModelRunsOnTheNodeThatHasIt(t *testing.T) {
	// small.gguf is not on this machine: the default list ("local") still
	// sends it to pc2, the node that has the file.
	p, _ := newNodePool(t, map[string]float64{},
		map[string]string{"small": "/app/models/small.gguf"}, nil)
	p.nodeOnly = map[string]bool{"small": true}

	assert.Equal(t, []string{"pc2"}, p.machinesFor("small"))
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}

func TestPool_NodeOnlyModelSkipsThisMachineInItsList(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"local", "pc2"}})
	p.nodeOnly = map[string]bool{"small": true}

	assert.Equal(t, []string{"pc2"}, p.machinesFor("small"), "this machine has no file to run")
}

func TestPool_NodeOnlyModelWithNoNodeStaysHere(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{},
		map[string]string{"other": "/app/models/other.gguf"}, nil)
	p.nodeOnly = map[string]bool{"other": true}

	assert.Equal(t, []string{"local"}, p.machinesFor("other"), "no node has it: llama-server says the file is missing")
}

func TestPool_NodeOnlyModelTooBigStillTriesItsNode(t *testing.T) {
	// big.gguf (22 GiB guess) is listed only on pc2's 15 GiB card. It fits nowhere,
	// but the load is tried on pc2, never counted on this machine's cards.
	p, _ := newNodePool(t, map[string]float64{"big": 22},
		map[string]string{"big": "/app/models/qwen/big.gguf"},
		map[string][]string{"big": {"pc2"}})

	assert.Equal(t, []string{"pc2:0"}, start(p, "big"))
}

func TestPool_TooBigWithThisMachineListedStaysHere(t *testing.T) {
	p, _ := newNodePool(t, map[string]float64{"big": 70},
		map[string]string{"big": "/app/models/qwen/big.gguf"},
		map[string][]string{"big": {"pc2", "local"}})

	assert.Equal(t, []string{"0", "1"}, start(p, "big"), "this machine is in its list: as before")
}

func TestPool_NodeSizeCountsEverySplitShard(t *testing.T) {
	p, reg := newNodePool(t, nil,
		map[string]string{"split": "/app/models/q/split-00001-of-00002.gguf"},
		map[string][]string{"split": {"pc2"}})
	require.NoError(t, reg.Update(nodes.Info{Name: "pc2", URL: "http://10.0.0.6:8089", ReserveGiB: 1,
		GPUs:  []nodes.GPU{{ID: "0", Name: "MI50", TotalGiB: 16}},
		Files: []nodes.File{{Path: "q/split-00001-of-00002.gguf", Bytes: 5 << 30}, {Path: "q/split-00002-of-00002.gguf", Bytes: 5 << 30}}}))

	assert.InDelta(t, 10*1.2+1, p.sizeOn("split", "pc2"), 0.01, "both 5 GiB shards, not only the first")
}

// copyNode makes pc2 one that takes files, and gives "other" a file on this
// machine that pc2 lacks.
func copyNode(t *testing.T, p *poolSwapper, reg *nodes.Registry, model string) {
	t.Helper()
	n, _ := reg.Get("pc2")
	info := n.Info
	info.Copy, info.System = true, &nodes.System{DiskFreeGiB: 100}
	require.NoError(t, reg.Update(info))
	file := filepath.Join(t.TempDir(), model+".gguf")
	require.NoError(t, os.WriteFile(file, []byte("gguf"), 0o644))
	p.modelFile[model] = file
	p.argv = map[string][]string{model: {"llama-server", "-m", file}}
}

func TestPool_CopyLetsANodeWithoutTheFileTakeIt(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"a": 30, "b": 30, "other": 6},
		map[string]string{}, map[string][]string{"other": {"local", "pc2"}})
	copyNode(t, p, reg, "other")
	start(p, "a")
	start(p, "b", "a")

	assert.NotEmpty(t, p.EvictionFor("other", []string{"a", "b"}), "switched off: as before")
	require.NoError(t, reg.SetCopy(true))
	assert.Empty(t, p.EvictionFor("other", []string{"a", "b"}))
	assert.Equal(t, []string{"pc2:0"}, start(p, "other", "a", "b"))
}

func TestPool_AnyPCCopiesOnlyWhenItMust(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"a": 30, "b": 30, "other": 6},
		map[string]string{}, map[string][]string{"other": {"auto"}})
	copyNode(t, p, reg, "other")
	require.NoError(t, reg.SetCopy(true))

	assert.Equal(t, []string{"0"}, start(p, "other"), "this machine has the file and room")
	start(p, "a")
	start(p, "b", "a")
	assert.Equal(t, []string{"pc2:0"}, start(p, "other", "a", "b"), "full here: copy it over")
}

func TestPool_PerPCSizeFitsASmallerCard(t *testing.T) {
	p, reg := newNodePool(t, map[string]float64{"small": 17},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})

	assert.Equal(t, []string{"0"}, start(p, "small"), "17 GiB is more than pc2's card")
	require.NoError(t, reg.SetPC("small", "pc2", nodes.PCSettings{Flags: "--n-cpu-moe 23", VRAMGiB: 14.9}))
	delete(p.placed, "small")
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"))
}
