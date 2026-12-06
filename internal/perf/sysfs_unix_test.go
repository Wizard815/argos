//go:build unix && !darwin

package perf

import (
	"os"
	"path/filepath"
	"testing"
)

func writeSys(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPerf_SysfsReadsAMDCardsWithoutTools(t *testing.T) {
	root := t.TempDir()
	// card0 is a display output with no VRAM; the MI50s are card1 and card2
	writeSys(t, filepath.Join(root, "card0", "device", "vendor"), "0x1a03")
	for _, c := range []string{"card1", "card2"} {
		dev := filepath.Join(root, c, "device")
		writeSys(t, filepath.Join(dev, "mem_info_vram_total"), "34342961152")
		writeSys(t, filepath.Join(dev, "mem_info_vram_used"), "17171480576")
		writeSys(t, filepath.Join(dev, "gpu_busy_percent"), "42")
		h := filepath.Join(dev, "hwmon", "hwmon3")
		writeSys(t, filepath.Join(h, "temp1_label"), "edge")
		writeSys(t, filepath.Join(h, "temp1_input"), "51000")
		writeSys(t, filepath.Join(h, "temp2_label"), "junction")
		writeSys(t, filepath.Join(h, "temp2_input"), "68000")
		writeSys(t, filepath.Join(h, "temp3_label"), "mem")
		writeSys(t, filepath.Join(h, "temp3_input"), "60000")
		writeSys(t, filepath.Join(h, "power1_average"), "187000000")
	}
	writeSys(t, filepath.Join(root, "card2", "device", "product_name"), "Radeon Instinct MI50")
	writeSys(t, filepath.Join(root, "card2", "device", "hwmon", "hwmon3", "pwm1"), "128")
	writeSys(t, filepath.Join(root, "card2", "device", "hwmon", "hwmon3", "pwm1_max"), "255")

	stats := readSysfsAt(root)
	if len(stats) != 2 {
		t.Fatalf("got %d cards, want 2", len(stats))
	}
	a, b := stats[0], stats[1]
	if a.ID != 0 || b.ID != 1 {
		t.Errorf("ids %d,%d: cards must be numbered 0..n-1 like HIP", a.ID, b.ID)
	}
	if a.Name != "AMD GPU (card1)" || b.Name != "Radeon Instinct MI50" {
		t.Errorf("names %q, %q", a.Name, b.Name)
	}
	if a.MemTotalMB != 32752 || a.MemUsedMB != 16376 || a.MemUtilPct != 50 {
		t.Errorf("vram %d/%d MB %.1f%%", a.MemUsedMB, a.MemTotalMB, a.MemUtilPct)
	}
	if a.GpuUtilPct != 42 || a.TempC != 51 || a.VramTempC != 60 || a.PowerDrawW != 187 {
		t.Errorf("busy %.0f temp %d mem %d power %.1f", a.GpuUtilPct, a.TempC, a.VramTempC, a.PowerDrawW)
	}
	if a.FanSpeedPct != 0 || b.FanSpeedPct < 50 || b.FanSpeedPct > 50.3 {
		t.Errorf("fan %.1f, %.1f", a.FanSpeedPct, b.FanSpeedPct)
	}
}

func TestPerf_SysfsNoCards(t *testing.T) {
	if got := readSysfsAt(t.TempDir()); len(got) != 0 {
		t.Fatalf("got %d cards from an empty root", len(got))
	}
	if got := readSysfsAt(filepath.Join(t.TempDir(), "missing")); len(got) != 0 {
		t.Fatal("a missing root must read as no cards")
	}
}
