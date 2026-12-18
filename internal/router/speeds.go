package router

import (
	"slices"
	"sync"

	"github.com/Wizard815/Argos/internal/nodes"
)

// SpeedBook is how fast each model writes on each machine (tokens a second,
// a running average of real answers). "auto" placement uses it to put a model
// on the machine where it runs fastest. It is process wide, like Prefills, so
// a config reload keeps what was learned; a restart learns it again.
type SpeedBook struct {
	mu sync.RWMutex
	tp map[string]map[string]float64 // model -> machine -> tokens/s
}

// Speeds is the engine's book.
var Speeds = &SpeedBook{tp: map[string]map[string]float64{}}

// speedWeight is how much one new answer moves the average.
const speedWeight = 0.3

// Record adds one answer's writing speed for model on machine ("local" or a
// node name). Short answers are noisy, so the caller skips them.
func (b *SpeedBook) Record(model, machine string, tps float64) {
	if model == "" || machine == "" || tps <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tp == nil {
		b.tp = map[string]map[string]float64{}
	}
	m := b.tp[model]
	if m == nil {
		m = map[string]float64{}
		b.tp[model] = m
	}
	if old, ok := m[machine]; ok {
		m[machine] = old + speedWeight*(tps-old)
	} else {
		m[machine] = tps
	}
}

// Get is model's speed on machine, false when it never ran there.
func (b *SpeedBook) Get(model, machine string) (float64, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	v, ok := b.tp[model][machine]
	return v, ok
}

// All is a copy of the book, for the Cluster page.
func (b *SpeedBook) All() map[string]map[string]float64 {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make(map[string]map[string]float64, len(b.tp))
	for m, by := range b.tp {
		c := make(map[string]float64, len(by))
		for k, v := range by {
			c[k] = v
		}
		out[m] = c
	}
	return out
}

// MachineOf is the machine a placement's cards are on: "local" for this
// machine's cards, a node's name for "<node>:<gpu>" cards, "" for none.
func MachineOf(cards []string) string {
	if len(cards) == 0 {
		return ""
	}
	if n, _ := nodes.SplitCard(cards[0]); n != "" {
		return n
	}
	return nodes.Local
}

// autoOption is one machine an "auto" model fits on, as fits scores it.
type autoOption struct {
	machine string
	ids     []string // the cards it would get there
	free    float64  // GiB free on the machine's cards now
	models  int      // models already running there
	busy    int      // requests those models are answering
	hot     float64  // the most any of ids is busy with other work (%), when the busy guard marks it
	prio    int      // the rank set on the Cluster page: higher goes first
	held    string   // why the PC is held back (hot, CPU or RAM near full); "" when it is not
}

// option sizes up machine m for fits: its free room and how busy it is.
func (p *poolSwapper) option(m string, ids, others []string, cards []poolCard, free func(poolCard) float64, hot map[string]bool) autoOption {
	o := autoOption{machine: m, ids: ids, held: p.heldBack(m, ids)}
	for _, c := range cards {
		if hot[c.id] && slices.Contains(ids, c.id) {
			o.hot = max(o.hot, p.otherBusy(c))
		}
	}
	if p.nodes != nil {
		o.prio = p.nodes.Priority()[m]
	}
	for _, c := range cards {
		o.free += max(free(c), 0)
	}
	for _, id := range others {
		if p.machineOf(id) == m {
			o.models++
			o.busy += p.busy[id]
		}
	}
	return o
}

// machineOf is the machine running model id: a node's name, else local.
func (p *poolSwapper) machineOf(id string) string {
	if p.onCPU[id] || p.cpuOnly[id] {
		return nodes.Local
	}
	if m := MachineOf(p.placed[id]); m != "" {
		return m
	}
	return nodes.Local
}

// speedTie is how close two machines' speeds are before the faster one stops
// winning outright and the quieter one gets the model instead.
const speedTie = 0.10

// bestOption picks where an "auto" model goes. PCs held back for heat or
// load drop out first while another PC has room. Then only the machines of the
// highest priority that it fits on count (all are 0, neutral, by default).
// Among those, each machine's speed is the
// model's measured writing speed there (a machine it never ran on counts as
// the middle of the others, so it gets tried), shared by the requests its
// other models are already answering, and by the compute other work takes on
// its cards (a card 80% busy with another app leaves a fifth). The fastest wins; within 10% the one
// running fewer models wins, then the one with the most free VRAM. With no
// speeds known it comes down to load and room, and the list order (this
// machine first) breaks a full tie.
func bestOption(target string, opts []autoOption) autoOption {
	// a PC held back (hot, or its CPU or RAM near full) only counts when every PC is
	if cool := slices.DeleteFunc(slices.Clone(opts), func(o autoOption) bool { return o.held != "" }); len(cool) > 0 {
		opts = cool
	}
	top := opts[0].prio
	for _, o := range opts {
		top = max(top, o.prio)
	}
	opts = slices.DeleteFunc(slices.Clone(opts), func(o autoOption) bool { return o.prio < top })
	speed := make([]float64, len(opts))
	var known []float64
	for i, o := range opts {
		if v, ok := Speeds.Get(target, o.machine); ok {
			speed[i] = v
			known = append(known, v)
		}
	}
	mid := 1.0
	if len(known) > 0 {
		slices.Sort(known)
		mid = known[len(known)/2]
		if len(known)%2 == 0 {
			mid = (known[len(known)/2-1] + known[len(known)/2]) / 2
		}
	}
	eff := make([]float64, len(opts))
	for i, o := range opts {
		if speed[i] == 0 {
			speed[i] = mid
		}
		eff[i] = speed[i] / float64(1+o.busy) * max(1-o.hot/100, 0.05)
	}
	best := 0
	for i := 1; i < len(opts); i++ {
		a, b := opts[i], opts[best]
		switch {
		case eff[i] > eff[best]*(1+speedTie):
			best = i
		case eff[best] > eff[i]*(1+speedTie):
		case a.models != b.models:
			if a.models < b.models {
				best = i
			}
		case a.free > b.free:
			best = i
		}
	}
	return opts[best]
}
