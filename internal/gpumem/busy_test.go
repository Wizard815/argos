package gpumem

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGPUMem_BusyFromROCmSMINvidiaSMIAndSysfs(t *testing.T) {
	assert.Equal(t, map[string]float64{"0": 100, "1": 3}, ParseROCmSMIBusy(`
============================ ROCm System Management Interface ============================
=================================== % time GPU is busy ===================================
GPU[0]		: GPU use (%): 100
GPU[1]		: GPU use (%): 3
==========================================================================================
`))
	assert.Equal(t, map[string]float64{"0": 87, "1": 0}, ParseNvidiaSMIBusy("0, 87\n1, 0\n"))

	root := t.TempDir()
	for card, busy := range map[string]string{"card10": "12\n", "card2": "100\n"} {
		dir := filepath.Join(root, card, "device")
		require.NoError(t, os.MkdirAll(dir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "mem_info_vram_total"), []byte("34342961152"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "gpu_busy_percent"), []byte(busy), 0o644))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(root, "card0", "device"), 0o755)) // a display with no VRAM
	assert.Equal(t, map[string]float64{"0": 100, "1": 12}, BusyFromSysfs(root), "numbered like FromSysfs: card2 first")
}
