package taste

import (
	"math/rand"
	"testing"

	"github.com/Wizard815/Argos/internal/draw/space"
)

// a pretend person who likes low poly and big tops
func judge(x []float64) int {
	m := space.FromVec(x)
	s := 1.0
	if m["lowpoly"] > 0.5 {
		s += 2
	}
	if m["top_scale"] > 1.2 {
		s += 2
	}
	return int(s)
}

func TestTaste_NoRatingsStartsFromDefaults(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	picks := Suggest(nil, nil, Request{Count: 6}, rng)
	if len(picks) != 6 {
		t.Fatalf("got %d picks", len(picks))
	}
	def := space.ToVec(space.Defaults())
	if dist2(picks[0].X, def) > 1e-9 || picks[0].Source != "start" {
		t.Errorf("first pick should be the defaults, got %v", picks[0])
	}
}

func TestTaste_LearnsFromStars(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	var samples []Sample
	avg := func(ps []Pick) float64 {
		s := 0
		for _, p := range ps {
			s += judge(p.X)
		}
		return float64(s) / float64(len(ps))
	}
	picks := Suggest(nil, nil, Request{Count: 12, Explore: 0.5}, rng)
	first := avg(picks)
	for round := 0; round < 4; round++ {
		for _, p := range picks {
			samples = append(samples, Sample{X: p.X, Stars: judge(p.X), Own: true})
		}
		m, err := Fit(samples)
		if err != nil {
			t.Fatal(err)
		}
		picks = Suggest(m, samples, Request{Count: 12, Explore: 0.2}, rng)
	}
	last := avg(picks)
	if last < 4 || last <= first {
		t.Errorf("taste didn't improve: first batch %.2f stars, last %.2f", first, last)
	}
}

func TestTaste_PredictsRatedPoints(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	var samples []Sample
	for i := 0; i < 40; i++ {
		x := space.Random(rng)
		samples = append(samples, Sample{X: x, Stars: judge(x), Own: true})
	}
	m, _ := Fit(samples)
	good := append([]float64(nil), samples[0].X...)
	good[space.Index("lowpoly")], good[space.Index("top_scale")] = 0.95, 0.95
	bad := append([]float64(nil), good...)
	bad[space.Index("lowpoly")], bad[space.Index("top_scale")] = 0.05, 0.05
	g, _ := m.Predict(good)
	b, _ := m.Predict(bad)
	if g <= b {
		t.Errorf("liked point predicted %.2f, disliked %.2f", g, b)
	}
}

func TestTaste_LocksAndWild(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	locks := map[string]float64{"color_mode": 2}
	samples := []Sample{{X: space.Random(rng), Stars: 5, Own: true}}
	m, _ := Fit(samples)
	picks := Suggest(m, samples, Request{Count: 8, Wild: 3, Locks: locks}, rng)
	wild := 0
	for _, p := range picks {
		if space.FromVec(p.X)["color_mode"] != 2 {
			t.Errorf("lock broken in %s pick", p.Source)
		}
		if p.Source == "wild" {
			wild++
		}
	}
	if len(picks) != 8 || wild != 3 {
		t.Errorf("got %d picks, %d wild", len(picks), wild)
	}
}

func TestTaste_AnchorStaysClose(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	anchor := space.Random(rng)
	picks := Suggest(nil, nil, Request{Count: 6, Anchors: [][]float64{anchor}}, rng)
	for _, p := range picks {
		if dist2(p.X, anchor) > 0.6 {
			t.Errorf("pick %v far from anchor (%.2f)", p.Source, dist2(p.X, anchor))
		}
	}
}

func TestTaste_OtherDrawingsCountLess(t *testing.T) {
	x := space.ToVec(space.Defaults())
	own, _ := Fit([]Sample{{X: x, Stars: 5, Own: true}})
	other, _ := Fit([]Sample{{X: x, Stars: 5, Own: false}})
	a, _ := own.Predict(x)
	b, _ := other.Predict(x)
	if a <= b {
		t.Errorf("own rating should pull harder: own %.2f other %.2f", a, b)
	}
}
