package main

import (
	"context"
	"encoding/json"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

const gib = 1 << 30

// readSystem is this machine's CPU, memory, disk (of the first models
// folder) and uptime, for the Cluster page. Anything it cannot read is 0.
func (a *agent) readSystem() *nodes.System {
	s := &nodes.System{Cores: runtime.NumCPU(), OS: runtime.GOOS}
	if p, err := cpu.Percent(0, false); err == nil && len(p) > 0 {
		s.CPUPercent = round1(p[0]) // since the last heartbeat
	}
	if l, err := load.Avg(); err == nil {
		s.Load1 = round1(l.Load1)
	}
	if m, err := mem.VirtualMemory(); err == nil {
		s.RAMTotalGiB, s.RAMUsedGiB = round1(float64(m.Total)/gib), round1(float64(m.Total-m.Available)/gib)
	}
	if len(a.s.models) > 0 {
		if d, err := disk.Usage(a.s.models[0]); err == nil {
			s.DiskTotalGiB, s.DiskFreeGiB = round1(float64(d.Total)/gib), round1(float64(d.Free)/gib)
		}
	}
	if u, err := host.Uptime(); err == nil {
		s.UptimeS = int64(u)
	}
	return s
}

func round1(v float64) float64 { return float64(int64(v*10+0.5)) / 10 }

// cardStat is one card's temperature, power and use.
type cardStat struct{ temp, power, busy float64 }

var (
	statMu   sync.Mutex
	statAt   time.Time
	statLast map[string]cardStat
)

// cardStats reads every card's temperature, power and use with rocm-smi or
// nvidia-smi, keyed by the id HIP/CUDA_VISIBLE_DEVICES takes. It is cached
// for 10 seconds: the tools take a moment and the heartbeat is every 5.
func cardStats() map[string]cardStat {
	statMu.Lock()
	defer statMu.Unlock()
	if time.Since(statAt) < 10*time.Second {
		return statLast
	}
	statAt = time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "rocm-smi", "--showtemp", "--showpower", "--showuse", "--json").Output(); err == nil {
		statLast = parseROCmStats(out)
	} else if out, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=index,temperature.gpu,power.draw,utilization.gpu",
		"--format=csv,noheader,nounits").Output(); err == nil {
		statLast = parseNvidiaStats(string(out))
	} else {
		statLast = nil
	}
	return statLast
}

// parseROCmStats reads rocm-smi --json: {"card0": {"Temperature (Sensor
// edge) (C)": "45.0", "Average Graphics Package Power (W)": "20.0",
// "GPU use (%)": "3"}, ...}. Key names differ between versions, so they are
// matched by their words.
func parseROCmStats(data []byte) map[string]cardStat {
	var raw map[string]map[string]any
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	out := map[string]cardStat{}
	for card, kv := range raw {
		id, ok := strings.CutPrefix(card, "card")
		if !ok {
			continue
		}
		var st cardStat
		for k, v := range kv {
			f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(toString(v), "W")), 64)
			if err != nil {
				continue
			}
			lk := strings.ToLower(k)
			switch {
			case strings.Contains(lk, "temperature") && (strings.Contains(lk, "edge") || st.temp == 0):
				st.temp = f
			case strings.Contains(lk, "power") && strings.Contains(lk, "(w)"):
				st.power = f
			case strings.Contains(lk, "gpu use"):
				st.busy = f
			}
		}
		out[id] = st
	}
	return out
}

func toString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	}
	return ""
}

// parseNvidiaStats reads "0, 45, 20.5, 3" lines.
func parseNvidiaStats(text string) map[string]cardStat {
	out := map[string]cardStat{}
	for _, line := range strings.Split(strings.TrimSpace(text), "\n") {
		f := strings.Split(line, ",")
		if len(f) < 4 {
			continue
		}
		num := func(s string) float64 { v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return v }
		out[strings.TrimSpace(f[0])] = cardStat{temp: num(f[1]), power: num(f[2]), busy: num(f[3])}
	}
	return out
}
