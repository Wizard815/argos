package router

import (
	"fmt"
	"strings"
	"sync"

	"github.com/Wizard815/Argos/internal/nodes"
)

// Hold-back: "auto" placement prefers the PC of highest priority, but a PC
// whose cards run hot or whose CPU or RAM is near full is held back, so the
// model goes to the next PC that has room. A held-back PC still gets the
// model when nothing else can take it. Node PCs report their temperatures
// and load in every heartbeat; this machine's come from Argos's own GPU and
// system readings (SetLocalHeatSource).

// LocalHeat is this machine's live readings: edge temperature per card id
// (°C), CPU and RAM use (%). Zero means not known.
type LocalHeat struct {
	TempC  map[string]float64
	CPUPct float64
	RAMPct float64
}

var (
	localHeatMu   sync.RWMutex
	localHeatFrom func() LocalHeat
)

// SetLocalHeatSource gives the pool this machine's temperatures and load.
func SetLocalHeatSource(f func() LocalHeat) {
	localHeatMu.Lock()
	localHeatFrom = f
	localHeatMu.Unlock()
}

// readLocalHeat is a var for tests.
var readLocalHeat = func() LocalHeat {
	localHeatMu.RLock()
	f := localHeatFrom
	localHeatMu.RUnlock()
	if f == nil {
		return LocalHeat{}
	}
	return f()
}

// heldBack says why machine m should be skipped for a model placed on card
// ids, or "" when it is fine. Called with p.mu held.
func (p *poolSwapper) heldBack(m string, ids []string) string {
	if !p.holdBack {
		return ""
	}
	var temps map[string]float64
	var cpu, ram float64
	if m == nodes.Local {
		h := readLocalHeat()
		temps, cpu, ram = h.TempC, h.CPUPct, h.RAMPct
	} else if p.nodes != nil {
		n, ok := p.nodes.Get(m)
		if !ok {
			return ""
		}
		temps = map[string]float64{}
		for _, g := range n.GPUs {
			temps[nodes.CardID(m, g.ID)] = g.TempC
		}
		if s := n.System; s != nil {
			cpu = s.CPUPercent
			if s.RAMTotalGiB > 0 {
				ram = s.RAMUsedGiB / s.RAMTotalGiB * 100
			}
		}
	}
	var why []string
	for _, id := range ids {
		if t := temps[id]; t > 0 && t >= p.holdTemp {
			why = append(why, fmt.Sprintf("GPU %s at %.0f°C", id, t))
		}
	}
	if cpu > 0 && cpu >= p.holdCPU {
		why = append(why, fmt.Sprintf("CPU %.0f%%", cpu))
	}
	if ram > 0 && ram >= p.holdRAM {
		why = append(why, fmt.Sprintf("RAM %.0f%%", ram))
	}
	return strings.Join(why, ", ")
}
