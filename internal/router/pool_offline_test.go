package router

import (
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router/scheduler"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// offlinePool is newNodePool plus "t400" on the same PC: a 3 GiB card that
// sees the same model files as pc2.
func offlinePool(t *testing.T, sizes map[string]float64, files map[string]string, machines map[string][]string) (*poolSwapper, *nodes.Registry) {
	t.Helper()
	p, reg := newNodePool(t, sizes, files, machines)
	require.NoError(t, reg.Update(nodes.Info{Name: "t400", URL: "http://10.0.0.6:8090",
		GPUs:  []nodes.GPU{{ID: "0", TotalGiB: 3}},
		Files: []nodes.File{{Path: "small.gguf", Bytes: 4 << 30}, {Path: "qwen/big.gguf", Bytes: 20 << 30}}}))
	p.nodeOnly = map[string]bool{}
	p.launcher = map[string]string{}
	p.cpuFallback = map[string]bool{}
	return p, reg
}

func TestPool_OfflineNodeSendsAModelElsewhere(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})
	require.NoError(t, reg.SetOffline("pc2", true, "fan"))

	assert.Empty(t, p.offlineWhy("small"))
	assert.Equal(t, []string{"0"}, start(p, "small"))

	require.NoError(t, reg.SetOffline("pc2", false, ""))
	assert.Equal(t, []string{"pc2:0"}, start(p, "small"), "back online, back on its first pick")
}

func TestPool_OfflineCardOnANode(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"small": 6},
		map[string]string{"small": "/app/models/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})
	require.NoError(t, reg.SetOffline("pc2:0", true, ""))

	n, _ := reg.Get("pc2")
	assert.True(t, n.TakenOffline, "its only card is offline")
	assert.Equal(t, []string{"0"}, start(p, "small"))
}

// The reason this exists: with the node only switched off, a model started
// with its own command, over SSH, on the very same card.
func TestPool_OfflineStopsTheModelsOwnCommand(t *testing.T) {
	for _, tc := range []struct {
		name, backend string
		launchers     map[string][]string
	}{
		{"backend named like the node", "pc2", nil},
		{"backend from the config", "pc2rocm", map[string][]string{"pc2": {"PC2rocm"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, reg := offlinePool(t, map[string]float64{"big": 14, "other": 5},
				map[string]string{"big": "/app/models/qwen/big.gguf"},
				map[string][]string{"big": {"pc2"}})
			p.nodeOnly["big"] = true
			p.launcher["big"] = tc.backend
			p.launchers = tc.launchers
			start(p, "other")
			require.NoError(t, reg.SetOffline("pc2", true, "fan broken"))

			why := p.offlineWhy("big")
			assert.Contains(t, why, "pc2 (fan broken)")
			assert.Empty(t, p.EvictionFor("big", []string{"other"}), "nothing unloads for a model that will not start")
			assert.Empty(t, start(p, "big", "other"), "not on the 3 GiB card either")
			assert.NotEmpty(t, p.offlineLaunch("big", []string{"remote-llama", tc.backend, "--port", "1"}))
		})
	}
}

func TestPool_OfflineOwnCommandIsRefusedEvenWithRoomHere(t *testing.T) {
	// not nodeOnly and picked for this machine, but its command goes to pc2
	p, reg := offlinePool(t, map[string]float64{"m": 6}, map[string]string{"m": "/x/other.gguf"},
		map[string][]string{"m": {"local"}})
	p.launcher["m"] = "pc2"
	p.cpuFallback["m"] = true
	assert.Empty(t, p.offlineWhy("m"))
	require.NoError(t, reg.SetOffline("pc2", true, ""))

	assert.NotEmpty(t, p.offlineWhy("m"))
	assert.Empty(t, start(p, "m"))
	assert.False(t, p.onCPU["m"], "its CPU fallback would run on pc2 too")
}

func TestPool_OfflineLeavesCPUModelsAlone(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"stt": 0}, map[string]string{"stt": "/x/stt.gguf"}, nil)
	p.cpuOnly["stt"] = true
	p.launcher["stt"] = "pc2"
	require.NoError(t, reg.SetOffline("pc2", true, ""))

	assert.Empty(t, p.offlineWhy("stt"))
	assert.Empty(t, p.offlineLaunch("stt", []string{"remote-llama", "pc2"}))
	assert.Empty(t, p.stranded([]string{"stt"}), "speech on that PC's CPU keeps running")
}

func TestPool_OfflineNeighbourNodeKeepsWorking(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"tiny": 2}, map[string]string{"tiny": "/m/small.gguf"},
		map[string][]string{"tiny": {"t400"}})
	p.launcher["tiny"] = "t400"
	require.NoError(t, reg.SetOffline("pc2", true, ""))

	assert.Empty(t, p.offlineWhy("tiny"))
	assert.Equal(t, []string{"t400:0"}, start(p, "tiny"))
	assert.Empty(t, p.stranded([]string{"tiny"}))
}

func TestPool_OfflineLocalCard(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"pinned": 6, "huge": 50}, nil, nil)
	p.pins["pinned"] = []string{"0"}
	start(p, "pinned")
	require.NoError(t, reg.SetOffline("0", true, ""))

	assert.Equal(t, []string{"pinned"}, p.stranded([]string{"pinned"}))
	assert.Equal(t, []string{"1"}, start(p, "pinned"), "its pinned card is offline: the other one")
	assert.NotEmpty(t, p.offlineWhy("huge"), "50 GiB does not fit on the card that is left")

	require.NoError(t, reg.SetOffline("1", true, ""))
	assert.Contains(t, p.offlineWhy("pinned"), "GPU 1 on this machine")
	assert.Empty(t, start(p, "pinned"))
}

func TestPool_OfflineAutoSkipsIt(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"big": 14}, map[string]string{"big": "/m/qwen/big.gguf"},
		map[string][]string{"big": {nodes.Auto}})
	p.nodeOnly["big"] = true
	assert.Equal(t, []string{"pc2:0"}, start(p, "big"))
	require.NoError(t, reg.SetOffline("pc2", true, ""))
	assert.NotEmpty(t, p.offlineWhy("big"), "only pc2 is big enough")
}

func TestPool_OfflineLaunchCatchesALateChange(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"small": 6}, map[string]string{"small": "/m/small.gguf"},
		map[string][]string{"small": {"pc2", "local"}})
	start(p, "small")
	assert.Empty(t, p.offlineLaunch("small", []string{"llama-server"}))
	require.NoError(t, reg.SetOffline("pc2", true, ""))
	assert.NotEmpty(t, p.offlineLaunch("small", []string{"llama-server"}), "placed there a moment ago")
	assert.Equal(t, []string{"small"}, p.stranded([]string{"small"}))
}

func TestPool_OfflineCardsStayListed(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"small": 6}, nil, nil)
	require.NoError(t, reg.SetOffline("pc2", true, ""))
	require.NoError(t, reg.SetOffline("1", true, ""))
	st := p.status(map[string]process.ProcessState{}, scheduler.Status{})
	off := map[string]bool{}
	for _, c := range st.Cards {
		off[c.ID] = c.Offline
	}
	assert.Equal(t, map[string]bool{"0": false, "1": true, "pc2:0": true, "t400:0": false}, off)
}

func TestPool_LauncherOf(t *testing.T) {
	for cmd, want := range map[string]string{
		"remote-llama rocm --port 1":                        "rocm",
		"/app/bin/remote-llama.sh Codebox -m x":             "codebox",
		`sh -c "exec /setup/remote-llama codebox --port 1"`: "codebox",
		"llama-server -m /m/remote-llama.gguf --port 1":     "",
		"llama-server -m x":                                 "",
	} {
		assert.Equal(t, want, launcherOf(cmd), cmd)
	}
}

// A failover selector asks which PCs are not answering: heartbeats say so.
func TestPool_UnreachableByHeartbeat(t *testing.T) {
	p, reg := offlinePool(t, map[string]float64{"stt": 2, "file": 2},
		map[string]string{"stt": "/x/stt.gguf", "file": "/x/file.gguf"}, nil)
	p.launcher["stt"] = "pc3rocm"
	p.launchers = map[string][]string{"pc3": {"PC3rocm"}}
	p.cpuOnly["stt"] = true

	assert.Equal(t, "not answering: pc3", p.unreachableWhy("stt"), "a node that never answered")
	require.NoError(t, reg.Update(nodes.Info{Name: "pc3", URL: "http://10.0.0.7:8089"}))
	assert.Empty(t, p.unreachableWhy("stt"))
	later := time.Now().Add(nodes.OfflineAfter + time.Second)
	reg.SetClock(func() time.Time { return later })
	assert.NotEmpty(t, p.unreachableWhy("stt"), "its heartbeats stopped")

	p.launcher["file"] = "nobody"
	assert.Empty(t, p.unreachableWhy("file"), "a backend no node is linked to is not known")
}
