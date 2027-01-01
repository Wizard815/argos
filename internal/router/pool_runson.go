package router

import (
	"regexp"
	"slices"
	"strings"

	"github.com/Wizard815/Argos/internal/nodes"
)

// AnyPC is RunsOn's answer for a model that may run on more than one PC.
const AnyPC = "*"

// PCReporter is a router that knows which PC a model is set to run on.
type PCReporter interface {
	// RunsOn is the PC model runs on when it loads: "" this one, AnyPC when
	// Argos picks between several, else the other PC's name.
	RunsOn(model string) string
}

// RunsOn implements PCReporter.
func (r *Pool) RunsOn(model string) string {
	r.swapper.mu.RLock()
	defer r.swapper.mu.RUnlock()
	return r.swapper.runsOn(model)
}

// runsOn goes by what is set (the pick, the config, the command), not by where
// the model is loaded now or which node answers, so the answer stays put.
// Called with p.mu held.
func (p *poolSwapper) runsOn(target string) string {
	if p.nodes == nil {
		return ""
	}
	if b := p.launcher[target]; b != "" {
		for node, backends := range p.launchers {
			if slices.ContainsFunc(backends, func(x string) bool { return strings.EqualFold(x, b) }) {
				return p.pcOf(strings.ToLower(node))
			}
		}
		for _, n := range p.nodes.List() {
			if strings.EqualFold(n.Name, b) {
				return p.pcOf(n.Name)
			}
		}
		return ""
	}
	if p.cpuOnly[target] || len(p.nodes.Split(target)) > 1 {
		return "" // llama-server itself runs here
	}
	pick := p.pickFor(target)
	var machines []string
	if p.nodeOnly[target] {
		if machines = p.nodeOnlyMachines(target, p.nodes.Expand(pick)); slices.Equal(machines, []string{nodes.Local}) {
			machines = pick // no node has the file now: what was picked
		}
	} else if slices.Contains(pick, nodes.Auto) && (p.spread[target] || p.even[target] || len(p.pins[target]) > 0) {
		return "" // tied to this machine's cards (autoMachines)
	} else {
		machines = pick
	}
	pcs := map[string]bool{}
	for _, m := range machines {
		base, _ := nodes.SplitMachine(m)
		if base == nodes.Any || base == nodes.Auto {
			return AnyPC
		}
		if base == nodes.Local {
			base = ""
		} else {
			base = p.pcOf(base)
		}
		pcs[base] = true
	}
	if len(pcs) > 1 {
		return AnyPC
	}
	for pc := range pcs {
		return pc
	}
	return ""
}

var containerID = regexp.MustCompile(`^[0-9a-f]{12}$`)

// pcOf is the PC a node is on: the name it gives (ARGOS_NODE_PC), so two nodes
// on one PC count as one, else the node's own name.
func (p *poolSwapper) pcOf(node string) string {
	if n, ok := p.nodes.Get(node); ok && n.Host != "" && !containerID.MatchString(n.Host) {
		return n.Host
	}
	return node
}
