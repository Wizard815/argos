package router

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Wizard815/Argos/internal/nodes"
)

// Offline targets (nodes.Registry.SetOffline): a node or a GPU nothing may
// use. The pool leaves its cards out of every plan, so a model that can run
// elsewhere does. A model that cannot is refused rather than started with its
// own command, because that command may reach the same PC over SSH.
//
// Models that run on the CPU are not touched: they use no GPU, and a PC whose
// card is broken can still do other work.

// OfflineGuard is implemented by routers that keep models off offline GPUs.
type OfflineGuard interface {
	// OfflineWhy says why model cannot start anywhere, "" when it can.
	OfflineWhy(model string) string
	// OfflineLaunch says why this start must not happen, "" when it may.
	// argv is the command about to run.
	OfflineLaunch(model string, argv []string) string
	// OnOffline is which of the running models use something offline.
	OnOffline(running []string) []string
	// Launchers is the remote-llama backend of each model that has one.
	Launchers() map[string]string
}

// ReachGuard is a router that knows which PCs are not answering.
type ReachGuard interface {
	// UnreachableWhy says why model's PC cannot be reached, "" when it can or
	// that is not known.
	UnreachableWhy(model string) string
}

// UnreachableWhy implements ReachGuard.
func (r *Pool) UnreachableWhy(model string) string {
	r.swapper.mu.RLock()
	defer r.swapper.mu.RUnlock()
	return r.swapper.unreachableWhy(model)
}

// unreachableWhy goes by the nodes' heartbeats: a model whose own command
// starts on a node (pool.nodes.launchers, or a node with the backend's name),
// or whose file only nodes have, cannot start while none of them answers.
// Called with p.mu held.
func (p *poolSwapper) unreachableWhy(target string) string {
	if p.nodes == nil {
		return ""
	}
	if b := p.launcher[target]; b != "" {
		var linked []string
		for node, backends := range p.launchers {
			if slices.ContainsFunc(backends, func(x string) bool { return strings.EqualFold(x, b) }) {
				linked = append(linked, strings.ToLower(node))
			}
		}
		online := false
		for _, n := range p.nodes.List() {
			if strings.EqualFold(n.Name, b) && !slices.Contains(linked, n.Name) {
				linked = append(linked, n.Name)
			}
			online = online || (n.Online && slices.Contains(linked, n.Name))
		}
		if online || len(linked) == 0 {
			return ""
		}
		slices.Sort(linked)
		return "not answering: " + strings.Join(linked, ", ")
	}
	if !p.nodeOnly[target] || p.cpuOnly[target] {
		return ""
	}
	for _, n := range p.nodes.Online() {
		if p.sizeOn(target, n.Name) > 0 {
			return ""
		}
	}
	return "no node that has its file is answering"
}

// remoteLlama finds "remote-llama <backend>" in a command, also inside a
// shell wrapper (sh -c '... remote-llama rocm ...').
var remoteLlama = regexp.MustCompile(`(?:^|[\s"'/])remote-llama(?:\.sh)?["']?\s+["']?([A-Za-z0-9_-]+)`)

// launcherOf is the remote-llama backend a command starts on, "" for a
// command that does not use it.
func launcherOf(cmd string) string {
	if m := remoteLlama.FindStringSubmatch(cmd); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// offlineVia is the offline target that the remote-llama backend reaches, ""
// when it reaches none. The backend picks its card in its own command, so one
// offline card on a node is enough to refuse it.
func (p *poolSwapper) offlineVia(backend string) string {
	if backend == "" || p.nodes == nil {
		return ""
	}
	for _, t := range p.nodes.OfflineTargets() {
		if nodes.IsLocalCard(t) {
			continue
		}
		node, _, _ := strings.Cut(t, ":")
		if strings.EqualFold(node, backend) || slices.ContainsFunc(p.launchers[node], func(b string) bool { return strings.EqualFold(b, backend) }) {
			return t
		}
	}
	return ""
}

// localCards is this machine's cards without the ones taken offline.
func (p *poolSwapper) localCards() []poolCard {
	if p.nodes == nil || !slices.ContainsFunc(p.cards, func(c poolCard) bool { return p.nodes.CardOffline(c.id) }) {
		return p.cards
	}
	return slices.DeleteFunc(slices.Clone(p.cards), func(c poolCard) bool { return p.nodes.CardOffline(c.id) })
}

// fallsToCPU reports whether target may run on the CPU when it does not fit:
// never when its command would do that on a PC that is offline.
func (p *poolSwapper) fallsToCPU(target string) bool {
	return p.cpuFallback[target] && p.offlineVia(p.launcher[target]) == ""
}

// withoutOffline drops from ms the machines target may not or cannot use
// because something is offline. A list that nothing offline touches is
// returned as it is. One that is touched keeps only machines that have the
// file and are big enough: the model is being sent somewhere it was not
// planned for, so it must not be tried on a card it can never fit.
func (p *poolSwapper) withoutOffline(target string, ms []string) []string {
	if p.cpuOnly[target] {
		return ms
	}
	if len(p.offlineFor(target, ms)) == 0 {
		return ms
	}
	noLocal := p.offlineVia(p.launcher[target]) != "" || (len(p.cards) > 0 && len(p.localCards()) == 0) || p.nodeOnly[target]
	var out []string
	for _, m := range ms {
		switch {
		case m == nodes.Local:
			if noLocal || !p.canHold(target, m) {
				continue
			}
		case p.sizeOn(target, m) == 0 || !p.canHold(target, m):
			continue
		}
		out = append(out, m)
	}
	return out
}

// offlineFor lists the offline targets target would otherwise have used: a
// node in its list or with its file, the PC its command starts on, or a card
// of this machine when it may run here.
func (p *poolSwapper) offlineFor(target string, ms []string) []string {
	off := p.nodes.OfflineTargets()
	if len(off) == 0 {
		return nil
	}
	var out []string
	add := func(t string) {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	if t := p.offlineVia(p.launcher[target]); t != "" {
		add(t)
	}
	pick := p.pickFor(target)
	anywhere := slices.Contains(pick, nodes.Any) || slices.Contains(pick, nodes.Auto) || p.nodeOnly[target]
	for _, t := range off {
		if slices.ContainsFunc(p.cards, func(c poolCard) bool { return c.id == t }) {
			if slices.Contains(ms, nodes.Local) && !p.nodeOnly[target] {
				add(t)
			}
			continue
		}
		node, _, _ := strings.Cut(t, ":")
		if slices.Contains(pick, node) {
			add(t)
			continue
		}
		if n, ok := p.nodes.Get(node); ok && anywhere {
			if _, has := nodes.FindFile(n.Files, p.modelFile[target]); has {
				add(t)
			}
		}
	}
	return out
}

// offlineWhy says why target cannot start anywhere because of what is
// offline, "" when it can. Called with p.mu held.
func (p *poolSwapper) offlineWhy(target string) string {
	if p.nodes == nil || p.cpuOnly[target] || p.fallsToCPU(target) || len(p.nodes.OfflineTargets()) == 0 {
		return ""
	}
	if len(p.machinesForAll(target)) > 0 {
		return ""
	}
	return p.offlineMessage(target, p.offlineFor(target, p.listedMachines(target)))
}

func (p *poolSwapper) offlineMessage(target string, off []string) string {
	notes := p.nodes.Offline()
	var parts []string
	for _, t := range off {
		name := t
		if slices.ContainsFunc(p.cards, func(c poolCard) bool { return c.id == t }) {
			name = "GPU " + t + " on this machine"
		}
		if notes[t] != "" {
			name += " (" + notes[t] + ")"
		}
		parts = append(parts, name)
	}
	return fmt.Sprintf("%s cannot start: taken offline: %s, and no other GPU can run it. Put it back online on Argos's Nodes page, or use another model.",
		target, strings.Join(parts, ", "))
}

// usesOffline reports whether id, running, uses something offline: a card it
// was placed on, or the PC its own command started on. Called with p.mu held.
func (p *poolSwapper) usesOffline(id string) bool {
	if p.cpuOnly[id] || p.onCPU[id] {
		return false
	}
	if slices.ContainsFunc(p.placed[id], p.nodes.CardOffline) {
		return true
	}
	return !p.onNode(id) && p.offlineVia(p.launcher[id]) != ""
}

// OfflineWhy implements OfflineGuard.
func (r *Pool) OfflineWhy(model string) string {
	r.swapper.mu.RLock()
	defer r.swapper.mu.RUnlock()
	return r.swapper.offlineWhy(model)
}

// OnOffline implements OfflineGuard.
func (r *Pool) OnOffline(running []string) []string {
	r.swapper.mu.RLock()
	defer r.swapper.mu.RUnlock()
	var out []string
	for _, id := range running {
		if r.swapper.usesOffline(id) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// Launchers implements OfflineGuard.
func (r *Pool) Launchers() map[string]string {
	return r.swapper.launcher
}

// OfflineLaunch implements OfflineGuard. It is the last check before a
// command runs, so it judges where this start really goes: a target may have
// been taken offline since the pool placed the model.
func (r *Pool) OfflineLaunch(model string, argv []string) string {
	return r.swapper.offlineLaunch(model, argv)
}

func (p *poolSwapper) offlineLaunch(model string, argv []string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.nodes == nil || len(p.nodes.OfflineTargets()) == 0 || p.cpuOnly[model] || p.onCPU[model] {
		return ""
	}
	if why := p.offlineWhy(model); why != "" {
		return why
	}
	for _, c := range p.placed[model] {
		if p.nodes.CardOffline(c) {
			return fmt.Sprintf("%s was about to start on %s, which was just taken offline; ask again and it starts elsewhere", model, c)
		}
	}
	if p.onNode(model) {
		return "" // argos-node runs it there; its own command is not used
	}
	if t := p.offlineVia(launcherOf(strings.Join(argv, " "))); t != "" {
		return p.offlineMessage(model, []string{t})
	}
	return ""
}

// offlineCards is the status of every card taken offline, so the pages show
// it instead of losing it. Its room is 0: nothing may use it.
func (p *poolSwapper) offlineCards() []PoolCardStatus {
	if p.nodes == nil {
		return nil
	}
	var out []PoolCardStatus
	for _, c := range p.cards {
		if p.nodes.CardOffline(c.id) {
			out = append(out, PoolCardStatus{ID: c.id, CapGiB: c.cap, Offline: true, Models: []string{}})
		}
	}
	for _, n := range p.nodes.List() {
		if !n.Online || n.Disabled {
			continue
		}
		for _, g := range n.GPUs {
			if id := nodes.CardID(n.Name, g.ID); p.nodes.CardOffline(id) {
				out = append(out, PoolCardStatus{ID: id, Node: n.Name, CapGiB: max(g.TotalGiB-n.ReserveGiB, 0), Offline: true, Models: []string{}})
			}
		}
	}
	return out
}
