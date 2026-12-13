package gpumem

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ROCmSMIBusyArgs is the rocm-smi call used to read how busy each card is.
// A var for tests.
var ROCmSMIBusyArgs = []string{"rocm-smi", "--showuse"}

// NvidiaSMIBusyArgs is the nvidia-smi call used to read how busy each card is.
var NvidiaSMIBusyArgs = []string{"nvidia-smi", "--query-gpu=index,utilization.gpu", "--format=csv,noheader,nounits"}

// Busy returns how busy each card's compute is now, 0-100 %, keyed like
// Used: rocm-smi's indices when it answers, then nvidia-smi's, else the sysfs
// cards numbered 0..n-1. It counts every process on the card. nil when
// nothing could be read.
func Busy() map[string]float64 {
	if out := run(ROCmSMIBusyArgs); out != "" {
		if busy := ParseROCmSMIBusy(out); len(busy) > 0 {
			return busy
		}
	}
	if out := run(NvidiaSMIBusyArgs); out != "" {
		if busy := ParseNvidiaSMIBusy(out); len(busy) > 0 {
			return busy
		}
	}
	return BusyFromSysfs(SysfsRoot)
}

func run(args []string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, args[0], args[1:]...).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

// rocmUseLine matches `GPU[0]		: GPU use (%): 100`.
var rocmUseLine = regexp.MustCompile(`^GPU\[(\d+)\]\s*:\s*GPU use \(%\)\s*:\s*(\d+(?:\.\d+)?)`)

// ParseROCmSMIBusy reads `rocm-smi --showuse` output.
func ParseROCmSMIBusy(text string) map[string]float64 {
	out := map[string]float64{}
	for _, line := range strings.Split(text, "\n") {
		m := rocmUseLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			continue
		}
		if v, err := strconv.ParseFloat(m[2], 64); err == nil {
			out[m[1]] = clampPct(v)
		}
	}
	return out
}

// ParseNvidiaSMIBusy reads `nvidia-smi --query-gpu=index,utilization.gpu
// --format=csv,noheader,nounits` output.
func ParseNvidiaSMIBusy(text string) map[string]float64 {
	out := map[string]float64{}
	for _, line := range strings.Split(text, "\n") {
		f := strings.Split(line, ",")
		if len(f) < 2 {
			continue
		}
		id := strings.TrimSpace(f[0])
		if _, err := strconv.Atoi(id); err != nil {
			continue
		}
		if v, err := strconv.ParseFloat(strings.TrimSpace(f[1]), 64); err == nil {
			out[id] = clampPct(v)
		}
	}
	return out
}

// BusyFromSysfs reads gpu_busy_percent for the cards FromSysfs lists, in the
// same 0..n-1 numbering.
func BusyFromSysfs(root string) map[string]float64 {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	type card struct {
		n    int
		busy float64
		ok   bool
	}
	var cards []card
	for _, e := range entries {
		m := cardDir.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		dev := filepath.Join(root, e.Name(), "device")
		if _, err := os.Stat(filepath.Join(dev, "mem_info_vram_total")); err != nil {
			continue // no VRAM: not one of FromSysfs's cards
		}
		n, _ := strconv.Atoi(m[1])
		c := card{n: n}
		if data, err := os.ReadFile(filepath.Join(dev, "gpu_busy_percent")); err == nil {
			if v, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64); err == nil {
				c.busy, c.ok = clampPct(v), true
			}
		}
		cards = append(cards, c)
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].n < cards[j].n })
	out := make(map[string]float64, len(cards))
	for i, c := range cards {
		if c.ok {
			out[strconv.Itoa(i)] = c.busy
		}
	}
	return out
}

func clampPct(v float64) float64 { return min(max(v, 0), 100) }
