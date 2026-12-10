package gpumem

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPUMem_ParseROCmSMI(t *testing.T) {
	text := `
GPU[0]		: VRAM Total Memory (B): 34342961152
GPU[0]		: VRAM Total Used Memory (B): 536870912
GPU[1]		: VRAM Total Memory (B): 34342961152
GPU[1]		: VRAM Total Used Memory (B): 0
`
	cards := ParseROCmSMI(text)
	require.Len(t, cards, 2)
	assert.Equal(t, "0", cards[0].ID)
	assert.InDelta(t, 31.98, cards[0].TotalGiB, 0.01)
	assert.Equal(t, "1", cards[1].ID)
}

func TestGPUMem_FromSysfs(t *testing.T) {
	root := t.TempDir()
	for _, card := range []string{"card10", "card2"} {
		dir := filepath.Join(root, card, "device")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "mem_info_vram_total"), []byte("34342961152\n"), 0o644))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(root, "card2-DP-1", "device"), 0o755))
	// A card with no VRAM counter (an iGPU) is skipped.
	require.NoError(t, os.MkdirAll(filepath.Join(root, "card3", "device"), 0o755))

	cards := FromSysfs(root)
	require.Len(t, cards, 2)
	// card2 then card10 (numeric order, not string order), renumbered from 0 as HIP does
	assert.Equal(t, "0", cards[0].ID)
	assert.Equal(t, "1", cards[1].ID)
	assert.Nil(t, FromSysfs(filepath.Join(root, "missing")))
}

func TestGPUMem_UsedFromROCmSMIAndSysfs(t *testing.T) {
	used := ParseROCmSMIUsed(`
GPU[0]		: VRAM Total Memory (B): 34342961152
GPU[0]		: VRAM Total Used Memory (B): 21474836480
GPU[1]		: VRAM Total Memory (B): 34342961152
GPU[1]		: VRAM Total Used Memory (B): 0
`)
	assert.Equal(t, map[string]float64{"0": 20, "1": 0}, used)

	root := t.TempDir()
	for card, bytes := range map[string]string{"card10": "1073741824", "card2": "3221225472"} {
		dir := filepath.Join(root, card, "device")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "mem_info_vram_total"), []byte("34342961152"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "mem_info_vram_used"), []byte(bytes), 0o644))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(root, "card0", "device"), 0o755)) // a display with no VRAM
	assert.Equal(t, map[string]float64{"0": 3, "1": 1}, UsedFromSysfs(root), "numbered like FromSysfs: card2 first")
}

func TestGPUMem_ParseNvidiaSMI(t *testing.T) {
	text := "0, 7680, 512\n1, 4096, 0\nbad line\n"
	cards, used := ParseNvidiaSMI(text)
	require.Len(t, cards, 2)
	assert.Equal(t, Card{ID: "0", TotalGiB: 7.5}, cards[0])
	assert.Equal(t, Card{ID: "1", TotalGiB: 4}, cards[1])
	assert.InDelta(t, 0.5, used["0"], 1e-9)
	assert.InDelta(t, 0.0, used["1"], 1e-9)
}

// A CUDA node (the P4 or T400) has no rocm-smi but still sees the host's AMD
// cards in sysfs: nvidia-smi must win over sysfs there.
func TestGPUMem_DetectPrefersNvidiaSMIOverSysfs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	root := t.TempDir()
	dev := filepath.Join(root, "card1", "device")
	require.NoError(t, os.MkdirAll(dev, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dev, "mem_info_vram_total"), []byte("34342961152\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dev, "mem_info_vram_used"), []byte("0\n"), 0o644))

	oldRoot, oldROCm, oldNv := SysfsRoot, ROCmSMIArgs, NvidiaSMIArgs
	t.Cleanup(func() { SysfsRoot, ROCmSMIArgs, NvidiaSMIArgs = oldRoot, oldROCm, oldNv })
	SysfsRoot = root
	ROCmSMIArgs = []string{"argos-test-no-such-rocm-smi"}
	NvidiaSMIArgs = []string{"sh", "-c", "echo '0, 8192, 1024'"}

	cards, source := Detect()
	assert.Equal(t, "nvidia-smi", source)
	require.Len(t, cards, 1)
	assert.Equal(t, Card{ID: "0", TotalGiB: 8}, cards[0])
	assert.InDelta(t, 1.0, Used()["0"], 1e-9)

	NvidiaSMIArgs = []string{"argos-test-no-such-nvidia-smi"}
	_, source = Detect()
	assert.Equal(t, "sysfs", source)
}
