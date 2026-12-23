package router

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/nodes"
)

// SimStep is one step of a dry run: "request" a model, "finish" one of its
// requests, "wait" some minutes, or "unload" it.
type SimStep struct {
	Op      string  `json:"op"`
	Model   string  `json:"model,omitempty"`
	Minutes float64 `json:"minutes,omitempty"`
}

// SimOverrides change the plan for one dry run only. Nil fields keep the
// running pool's values.
type SimOverrides struct {
	ReserveGiB     *float64           `json:"reserve_gib,omitempty"`
	ProtectSeconds *float64           `json:"protect_seconds,omitempty"`
	Persistent     []string           `json:"persistent,omitempty"`
	Sizes          map[string]float64 `json:"sizes,omitempty"` // GiB per model, as a vram: would set
	// Live starts from what is loaded now instead of an empty pool.
	Live bool `json:"live,omitempty"`
}

// SimCard is one GPU after a step.
type SimCard struct {
	ID      string   `json:"id"`
	Node    string   `json:"node,omitempty"`
	CapGiB  float64  `json:"cap_gib"`
	UsedGiB float64  `json:"used_gib"`
	FreeGiB float64  `json:"free_gib"`
	Models  []string `json:"models"`
	// Use is the GiB each of Models holds on this card
	Use map[string]float64 `json:"use"`
}

// SimRunning is one loaded model after a step.
type SimRunning struct {
	ID    string   `json:"id"`
	Cards []string `json:"cards"`
	OnCPU bool     `json:"on_cpu,omitempty"`
	Busy  int      `json:"busy"`
}

// SimState is the pool after a step.
type SimState struct {
	ClockS    float64      `json:"clock_s"`
	Cards     []SimCard    `json:"cards"`
	Queue     []string     `json:"queue"`
	Running   []SimRunning `json:"running"`
	UsedGiB   float64      `json:"used_gib"`
	BudgetGiB float64      `json:"budget_gib"`
}

// SimResult is what one step did.
type SimResult struct {
	Step        int      `json:"step"`
	Op          string   `json:"op"`
	Model       string   `json:"model"`
	Result      string   `json:"result"` // loaded, served, queued, finished, waited, unloaded, error
	Cards       []string `json:"cards,omitempty"`
	OnCPU       bool     `json:"on_cpu,omitempty"`
	Evicted     []string `json:"evicted,omitempty"`
	Note        string   `json:"note"`
	LoadSeconds float64  `json:"load_seconds,omitempty"`
	Drained     []string `json:"drained,omitempty"`
	State       SimState `json:"state"`
}

// Simulator is a router that can dry-run steps (the pool router).
type Simulator interface {
	Simulate(steps []SimStep, o SimOverrides) ([]SimResult, error)
}

// Simulate runs steps through a throwaway copy of the pool: the same fits,
// eviction order, machine picks, node cards and CPU rules as a real swap, on a
// clock that only moves when a model loads (its measured load time, or one
// second per GiB) or a step waits. The running pool is not touched.
func (r *Pool) Simulate(steps []SimStep, o SimOverrides) ([]SimResult, error) {
	var running []string
	if o.Live {
		for id := range r.RunningModels() {
			running = append(running, id)
		}
		slices.Sort(running)
	}
	return r.swapper.simulate(steps, o, running)
}

func (p *poolSwapper) simulate(steps []SimStep, o SimOverrides, running []string) ([]SimResult, error) {
	if len(steps) == 0 || len(steps) > 500 {
		return nil, fmt.Errorf("give 1 to 500 steps")
	}
	s := p.simCopy(o, running)
	known := func(id string) bool { _, ok := p.sizes[id]; return ok }

	queue := []string{}
	var request func(model string) SimResult
	request = func(model string) SimResult {
		if !known(model) {
			return SimResult{Result: "error", Note: model + " is not a model of this pool"}
		}
		if slices.Contains(running, model) {
			s.busy[model]++
			s.lastUsed[model] = s.now()
			return SimResult{Result: "served", Cards: slices.Clone(s.placed[model]), OnCPU: s.onCPU[model] || s.cpuOnly[model], Note: "already loaded"}
		}
		if why := s.offlineWhy(model); why != "" {
			return SimResult{Result: "error", Note: why}
		}
		evict := s.evictionForLocked(model, running)
		var waits []string
		for _, e := range evict {
			if s.busy[e] > 0 {
				waits = append(waits, e+" (serving)")
			} else if ok, left := s.staysLoadedLocked(e); ok {
				waits = append(waits, fmt.Sprintf("%s (used %.0fs ago, kept %.0fs more)", e, s.protectWindow().Seconds()-left, left))
			}
		}
		if len(waits) > 0 {
			if !slices.Contains(queue, model) {
				queue = append(queue, model)
			}
			return SimResult{Result: "queued", Note: "waits for " + strings.Join(waits, ", ")}
		}
		s.mu.Unlock()
		s.OnSwapStart(model, running)
		s.mu.Lock()
		running = slices.DeleteFunc(running, func(id string) bool { return slices.Contains(evict, id) })
		for _, e := range evict {
			delete(s.busy, e)
			delete(s.onCPU, e)
		}
		running = append(running, model)
		took := s.reloadCost(model)
		s.clock = s.clock.Add(took)
		s.loadTime[model] = took
		s.busy[model] = 1
		s.lastUsed[model] = s.now()
		res := SimResult{Result: "loaded", Cards: slices.Clone(s.placed[model]), OnCPU: s.onCPU[model] || s.cpuOnly[model],
			Evicted: evict, LoadSeconds: round2(took.Seconds())}
		where := "on GPU " + strings.Join(res.Cards, ",")
		if res.OnCPU {
			where = "on the CPU"
		} else if len(res.Cards) > 0 && s.onNode(model) {
			n, _ := nodes.SplitCard(res.Cards[0])
			ids := make([]string, len(res.Cards))
			for i, c := range res.Cards {
				_, ids[i] = nodes.SplitCard(c)
			}
			where = "on " + n + " GPU " + strings.Join(ids, ",")
		}
		res.Note = fmt.Sprintf("loaded %s in %.0fs", where, took.Seconds())
		if len(evict) > 0 {
			res.Note += ", evicting " + strings.Join(evict, ", ")
		}
		if size := s.simSize(model); size > 0 && !res.OnCPU {
			res.Note += fmt.Sprintf(" (%.1f GiB)", size)
		}
		return res
	}
	drain := func() []string {
		var out []string
		for _, q := range slices.Clone(queue) {
			r := request(q)
			if r.Result != "queued" {
				queue = slices.DeleteFunc(queue, func(x string) bool { return x == q })
				out = append(out, q+": "+r.Note)
			}
		}
		return out
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	var out []SimResult
	for i, st := range steps {
		model := strings.TrimSpace(st.Model)
		var r SimResult
		switch st.Op {
		case "request":
			r = request(model)
		case "finish":
			if s.busy[model] <= 0 {
				r = SimResult{Result: "error", Note: model + " has no request in flight"}
				break
			}
			if s.busy[model]--; s.busy[model] <= 0 {
				delete(s.busy, model)
			}
			s.lastUsed[model] = s.now()
			r = SimResult{Result: "finished", Drained: drain()}
		case "wait":
			s.clock = s.clock.Add(time.Duration(st.Minutes * float64(time.Minute)))
			r = SimResult{Result: "waited", Note: fmt.Sprintf("%g min", st.Minutes), Drained: drain()}
		case "unload":
			if !slices.Contains(running, model) {
				r = SimResult{Result: "error", Note: model + " is not loaded"}
				break
			}
			running = slices.DeleteFunc(running, func(id string) bool { return id == model })
			delete(s.placed, model)
			delete(s.shares, model)
			delete(s.onCPU, model)
			delete(s.busy, model)
			r = SimResult{Result: "unloaded", Drained: drain()}
		default:
			r = SimResult{Result: "error", Note: fmt.Sprintf("unknown step %q", st.Op)}
		}
		r.Step, r.Op, r.Model = i+1, st.Op, model
		r.State = s.simState(running, queue)
		out = append(out, r)
	}
	return out, nil
}

// simSwapper is a poolSwapper copy with its own clock.
type simSwapper struct {
	*poolSwapper
	clock time.Time
}

// simCopy copies the pool's settings and measured load times, applies the
// overrides, and starts from running (placed where the real pool placed them).
func (p *poolSwapper) simCopy(o SimOverrides, running []string) *simSwapper {
	p.mu.RLock()
	defer p.mu.RUnlock()
	s := &simSwapper{clock: time.Unix(0, 0)}
	c := &poolSwapper{
		logger:  logmon.NewWriter(io.Discard),
		budget:  p.budget,
		protect: p.protect,
		// read-only after construction: shared
		pins: p.pins, spread: p.spread, even: p.even, nodes: p.nodes, modelFile: p.modelFile, nodeOnly: p.nodeOnly,
		launcher: p.launcher, launchers: p.launchers,
		machines: maps.Clone(p.machines), defMachines: slices.Clone(p.defMachines), // the Nodes page changes these
		cpuFallback: p.cpuFallback, cpuOnly: p.cpuOnly, reserveShare: p.reserveShare, nodeReserve: p.nodeReserve,
		protectWaits: p.protectWaits, protectWait: p.protectWait, maxWait: p.maxWait,
		holdBack: p.holdBack, holdTemp: p.holdTemp, holdCPU: p.holdCPU, holdRAM: p.holdRAM,
		// copied: the dry run changes them
		persistent: maps.Clone(p.persistent),
		sizes:      maps.Clone(p.sizes),
		cards:      slices.Clone(p.cards),
		loadTime:   maps.Clone(p.loadTime),
		placed:     map[string][]string{},
		shares:     map[string]map[string]float64{},
		failedOn:   map[string]map[string]time.Time{},
		retry:      map[string]bool{},
		onCPU:      map[string]bool{},
		outside:    map[string]float64{}, // another app's VRAM is not part of the plan
		busy:       map[string]int{},
		lastUsed:   map[string]time.Time{},
	}
	for _, id := range running {
		if cards, ok := p.placed[id]; ok {
			c.placed[id] = slices.Clone(cards)
		}
		if sh, ok := p.shares[id]; ok {
			c.shares[id] = maps.Clone(sh)
		}
		if p.onCPU[id] {
			c.onCPU[id] = true
		}
		c.lastUsed[id] = s.clock.Add(-time.Hour) // idle: nothing protects it at the start
	}
	if c.loadTime == nil {
		c.loadTime = map[string]time.Duration{}
	}
	if o.ProtectSeconds != nil {
		c.protect = time.Duration(*o.ProtectSeconds * float64(time.Second))
	}
	if o.Persistent != nil {
		c.persistent = map[string]bool{}
		for _, id := range o.Persistent {
			c.persistent[id] = true
		}
	}
	for id, g := range o.Sizes {
		if g >= 0 {
			c.sizes[id] = g
		}
	}
	if o.ReserveGiB != nil && len(c.cards) > 0 {
		share := *o.ReserveGiB / float64(len(c.cards))
		for i := range c.cards {
			if c.cards[i].node != "" {
				continue
			}
			c.cards[i].cap = max(c.cards[i].cap+c.reserveShare-share, 0)
			c.cards[i].reserve = share
		}
		c.budget += (c.reserveShare - share) * float64(len(c.cards))
		c.reserveShare = share
	}
	s.poolSwapper = c
	c.now = func() time.Time { return s.clock }
	return s
}

func (s *simSwapper) now() time.Time { return s.clock }

func (s *simSwapper) protectWindow() time.Duration {
	w := s.protect
	if s.protectWait > 0 && s.protectWait < w {
		w = s.protectWait
	}
	return w
}

// staysLoadedLocked is StaysLoaded without the lock.
func (s *simSwapper) staysLoadedLocked(id string) (bool, float64) {
	if !s.protectWaits || s.protect <= 0 {
		return false, 0
	}
	t, ok := s.lastUsed[id]
	if !ok {
		return false, 0
	}
	left := s.protectWindow() - s.now().Sub(t)
	if left <= 0 {
		return false, 0
	}
	return true, left.Seconds()
}

// simSize is the GiB the model takes where it was placed.
func (s *simSwapper) simSize(id string) float64 {
	if cards := s.placed[id]; len(cards) > 0 && s.onNode(id) {
		n, _ := nodes.SplitCard(cards[0])
		return s.sizeOn(id, n)
	}
	return s.sizes[id]
}

func (s *simSwapper) simState(running, queue []string) SimState {
	st := SimState{ClockS: round2(s.now().Sub(time.Unix(0, 0)).Seconds()), Queue: slices.Clone(queue), BudgetGiB: round2(s.budget)}
	for _, c := range s.allCards() {
		sc := SimCard{ID: c.id, Node: c.node, CapGiB: round2(c.cap), Models: []string{}, Use: map[string]float64{}}
		for _, m := range running {
			if u := s.usage(m, c); u > 0 {
				sc.UsedGiB += u
				sc.Models = append(sc.Models, m)
				sc.Use[m] = round2(u)
			}
		}
		sc.FreeGiB = round2(max(c.cap-sc.UsedGiB, 0))
		sc.UsedGiB = round2(sc.UsedGiB)
		st.Cards = append(st.Cards, sc)
	}
	for _, m := range running {
		st.Running = append(st.Running, SimRunning{ID: m, Cards: slices.Clone(s.placed[m]), OnCPU: s.onCPU[m] || s.cpuOnly[m], Busy: s.busy[m]})
		if !s.onCPU[m] && !s.cpuOnly[m] {
			st.UsedGiB += s.simSize(m)
		}
	}
	st.UsedGiB = round2(st.UsedGiB)
	return st
}

func round2(f float64) float64 { return float64(int64(f*100+0.5)) / 100 }
