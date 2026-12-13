// Package taste learns which generator settings Wizard likes from star
// ratings and picks the next batch to try.
//
// It is a small Gaussian process over the settings vector: no images, no
// pretrained weights, nothing but the ratings given here. It only ever
// chooses numbers for Blender; Blender makes every model.
package taste

import (
	"errors"
	"math"
	"math/rand"
	"sort"

	"github.com/Wizard815/Argos/internal/draw/space"
)

// Sample is one rated variant.
type Sample struct {
	X     []float64 // unit-cube settings
	Stars int       // 1..5
	Own   bool      // rated on this drawing (other drawings count less)
}

// Model is a fitted Gaussian process.
type Model struct {
	xs     [][]float64
	alpha  []float64
	chol   [][]float64
	mean   float64
	length float64
	signal float64
}

const (
	defaultLength = 0.35
	signalVar     = 1.0
	noiseOwn      = 0.15
	noiseOther    = 0.6
	maxSamples    = 600
)

func target(stars int) float64 { return (float64(stars) - 3) / 2 }

// Fit trains on the samples. With no samples it returns nil.
func Fit(samples []Sample) (*Model, error) {
	if len(samples) == 0 {
		return nil, nil
	}
	if len(samples) > maxSamples {
		// keep this drawing's ratings first, then the newest others
		own := []Sample{}
		other := []Sample{}
		for _, s := range samples {
			if s.Own {
				own = append(own, s)
			} else {
				other = append(other, s)
			}
		}
		if len(own) > maxSamples {
			own = own[len(own)-maxSamples:]
		}
		room := maxSamples - len(own)
		if len(other) > room {
			other = other[len(other)-room:]
		}
		samples = append(own, other...)
	}
	n := len(samples)
	m := &Model{length: defaultLength, signal: signalVar}
	ys := make([]float64, n)
	for i, s := range samples {
		m.xs = append(m.xs, s.X)
		ys[i] = target(s.Stars)
	}
	// prior: an unseen look is worth 3 stars (target 0)
	k := make([][]float64, n)
	for i := range k {
		k[i] = make([]float64, n)
		for j := 0; j <= i; j++ {
			v := m.kernel(m.xs[i], m.xs[j])
			k[i][j], k[j][i] = v, v
		}
		if samples[i].Own {
			k[i][i] += noiseOwn
		} else {
			k[i][i] += noiseOther
		}
	}
	l, err := cholesky(k)
	if err != nil {
		return nil, err
	}
	m.chol = l
	r := make([]float64, n)
	for i := range r {
		r[i] = ys[i] - m.mean
	}
	m.alpha = solveUpper(l, solveLower(l, r))
	return m, nil
}

func (m *Model) kernel(a, b []float64) float64 {
	d := 0.0
	for i := range a {
		t := a[i] - b[i]
		d += t * t
	}
	return m.signal * math.Exp(-d/(2*m.length*m.length*float64(len(a))/8))
}

// Predict returns the expected rating (in stars) and its uncertainty.
func (m *Model) Predict(x []float64) (stars, std float64) {
	if m == nil {
		return 3, 1
	}
	ks := make([]float64, len(m.xs))
	mu := m.mean
	for i, xi := range m.xs {
		ks[i] = m.kernel(x, xi)
		mu += ks[i] * m.alpha[i]
	}
	v := solveLower(m.chol, ks)
	vv := 0.0
	for _, t := range v {
		vv += t * t
	}
	variance := math.Max(1e-9, m.signal-vv)
	return 3 + 2*mu, 2 * math.Sqrt(variance)
}

// Request is what the next batch should look like.
type Request struct {
	Count   int                // variants to pick
	Explore float64            // 0 = only refine favourites, 1 = try new things
	Wild    int                // fully random variants on top
	Anchors [][]float64        // settings to search around (a picked variant, a tweak)
	Locks   map[string]float64 // settings that must not change
	Made    [][]float64        // variants this drawing already has
}

// Pick is one chosen variant.
type Pick struct {
	X      []float64
	Source string  // start, taste, anchor, wild
	Guess  float64 // predicted stars
}

// Suggest picks the next batch from the model and the samples it saw.
func Suggest(m *Model, samples []Sample, req Request, rng *rand.Rand) []Pick {
	if req.Count <= 0 {
		return nil
	}
	locks := req.Locks
	var picks []Pick
	add := func(x []float64, src string) {
		x = space.ApplyLocks(x, locks)
		g, _ := m.Predict(x)
		picks = append(picks, Pick{X: x, Source: src, Guess: round2(g)})
	}

	// parents: anchors first, then the best rated
	type scored struct {
		x []float64
		y float64
	}
	var parents []scored
	for _, a := range req.Anchors {
		parents = append(parents, scored{a, 10})
	}
	rated := append([]Sample(nil), samples...)
	sort.SliceStable(rated, func(i, j int) bool {
		if rated[i].Stars != rated[j].Stars {
			return rated[i].Stars > rated[j].Stars
		}
		return rated[i].Own && !rated[j].Own
	})
	for _, s := range rated {
		if s.Stars >= 4 || len(parents) < 3 {
			parents = append(parents, scored{s.X, float64(s.Stars)})
		}
		if len(parents) >= 12 {
			break
		}
	}

	wild := req.Wild
	count := req.Count - wild
	if count < 0 {
		count, wild = 0, req.Count
	}

	if m == nil && len(req.Anchors) == 0 {
		// nothing learned yet: the defaults, then spread around them
		def := space.ToVec(space.Defaults())
		if count > 0 {
			add(def, "start")
		}
		for i := 1; len(picks) < count; i++ {
			sigma, rate := 0.2+0.3*req.Explore, 0.5
			if i%3 == 0 {
				sigma, rate = 0.5, 0.8 // a few far from the defaults
			}
			add(space.Mutate(def, sigma, rate, rng), "start")
		}
	} else {
		// candidate pool
		var pool [][]float64
		var src []string
		for i := 0; i < 400; i++ {
			pool = append(pool, space.Random(rng))
			src = append(src, "taste")
		}
		for _, p := range parents {
			n := 120
			s := "taste"
			if p.y == 10 {
				n, s = 300, "anchor"
			}
			for i := 0; i < n; i++ {
				sigma := 0.05 + 0.2*rng.Float64()*(0.5+req.Explore)
				pool = append(pool, space.Mutate(p.x, sigma, 0.35, rng))
				src = append(src, s)
			}
		}
		kappa := 0.2 + 2.0*req.Explore
		score := make([]float64, len(pool))
		for i, x := range pool {
			x = space.ApplyLocks(x, locks)
			pool[i] = x
			mu, sd := m.Predict(x)
			score[i] = mu + kappa*sd
			if src[i] == "anchor" {
				score[i] += 2 // stay near what was asked for
			}
			for _, made := range req.Made {
				if dist2(x, made) < 1e-6 {
					score[i] -= 5 // already made
					break
				}
			}
		}
		var chosen [][]float64
		for len(chosen) < count {
			best, bi := math.Inf(-1), -1
			for i, x := range pool {
				s := score[i]
				for _, c := range chosen {
					s -= 1.5 * math.Exp(-dist2(x, c)/(2*0.12*0.12*float64(len(x))/8))
				}
				if s > best {
					best, bi = s, i
				}
			}
			if bi < 0 {
				break
			}
			chosen = append(chosen, pool[bi])
			add(pool[bi], src[bi])
		}
	}
	for i := 0; i < wild; i++ {
		add(space.Random(rng), "wild")
	}
	return picks
}

// Influence ranks settings by how much the predicted rating moves when
// each one alone sweeps its range around the best sample.
func Influence(m *Model, samples []Sample) []Effect {
	if m == nil || len(samples) == 0 {
		return nil
	}
	best := samples[0]
	for _, s := range samples {
		if s.Stars > best.Stars || (s.Stars == best.Stars && s.Own && !best.Own) {
			best = s
		}
	}
	var out []Effect
	for i, p := range space.Params {
		lo, hi := math.Inf(1), math.Inf(-1)
		bestU, bestY := 0.0, math.Inf(-1)
		for k := 0; k <= 10; k++ {
			x := append([]float64(nil), best.X...)
			x[i] = float64(k) / 10
			y, _ := m.Predict(x)
			lo, hi = math.Min(lo, y), math.Max(hi, y)
			if y > bestY {
				bestY, bestU = y, x[i]
			}
		}
		out = append(out, Effect{Name: p.Name, Label: p.Label, Swing: round2(hi - lo),
			Best: space.FromVec(vecWith(best.X, i, bestU))[p.Name]})
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Swing > out[b].Swing })
	return out
}

// Effect is how much one setting matters to the learned taste.
type Effect struct {
	Name  string  `json:"name"`
	Label string  `json:"label"`
	Swing float64 `json:"swing"` // stars between its worst and best value
	Best  float64 `json:"best"`  // the value the model likes most
}

func vecWith(x []float64, i int, v float64) []float64 {
	y := append([]float64(nil), x...)
	y[i] = v
	return y
}

func dist2(a, b []float64) float64 {
	d := 0.0
	for i := range a {
		t := a[i] - b[i]
		d += t * t
	}
	return d
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

var errNotPD = errors.New("taste: kernel matrix not positive definite")

func cholesky(a [][]float64) ([][]float64, error) {
	n := len(a)
	l := make([][]float64, n)
	for i := range l {
		l[i] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		for j := 0; j <= i; j++ {
			s := a[i][j]
			for k := 0; k < j; k++ {
				s -= l[i][k] * l[j][k]
			}
			if i == j {
				if s <= 0 {
					return nil, errNotPD
				}
				l[i][i] = math.Sqrt(s)
			} else {
				l[i][j] = s / l[j][j]
			}
		}
	}
	return l, nil
}

func solveLower(l [][]float64, b []float64) []float64 {
	x := make([]float64, len(b))
	for i := range b {
		s := b[i]
		for k := 0; k < i; k++ {
			s -= l[i][k] * x[k]
		}
		x[i] = s / l[i][i]
	}
	return x
}

func solveUpper(l [][]float64, b []float64) []float64 {
	n := len(b)
	x := make([]float64, n)
	for i := n - 1; i >= 0; i-- {
		s := b[i]
		for k := i + 1; k < n; k++ {
			s -= l[k][i] * x[k]
		}
		x[i] = s / l[i][i]
	}
	return x
}
