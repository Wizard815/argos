package space

import (
	"math/rand"
	"os"
	"regexp"
	"strconv"
	"testing"
)

func TestSpace_RoundTrip(t *testing.T) {
	def := Defaults()
	got := FromVec(ToVec(def))
	for k, v := range def {
		if got[k] != v {
			t.Errorf("%s: got %v want %v", k, got[k], v)
		}
	}
}

func TestSpace_ClampAndRound(t *testing.T) {
	p := Params[Index("posterize")]
	if v := p.Clamp(99); v != p.Max {
		t.Errorf("clamp high: %v", v)
	}
	if v := p.Clamp(2.6); v != 3 {
		t.Errorf("int rounding: %v", v)
	}
	x := FromVec([]float64{-5, 5})
	if x["inflate"] != Params[0].Min || x["puff"] != Params[1].Max {
		t.Errorf("vector not clamped: %v %v", x["inflate"], x["puff"])
	}
}

func TestSpace_LocksWin(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	locks := map[string]float64{"hue": 0.9, "lowpoly": 0.5}
	for i := 0; i < 20; i++ {
		m := FromVec(ApplyLocks(Random(rng), locks))
		if m["hue"] != 0.9 || m["lowpoly"] != 0.5 {
			t.Fatalf("lock ignored: %v", m)
		}
	}
}

func TestSpace_MutateStaysInCube(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	x := ToVec(Defaults())
	for i := 0; i < 200; i++ {
		y := Mutate(x, 0.8, 1, rng)
		for _, v := range y {
			if v < 0 || v > 1 {
				t.Fatalf("out of cube: %v", v)
			}
		}
	}
}

// Every searchable setting must exist in the Blender script's DEFAULTS,
// with the same default.
func TestSpace_MatchesBlenderScript(t *testing.T) {
	b, err := os.ReadFile("../blender/generate.py")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range Params {
		re := regexp.MustCompile(`"` + p.Name + `":\s*([-0-9.]+)`)
		m := re.FindSubmatch(b)
		if m == nil {
			t.Errorf("%s missing from generate.py DEFAULTS", p.Name)
			continue
		}
		if py, err := strconv.ParseFloat(string(m[1]), 64); err != nil || py != p.Default {
			t.Errorf("%s default: Go %v, Python %s", p.Name, p.Default, m[1])
		}
	}
	for k := range Fixed {
		if !regexp.MustCompile(`"` + k + `":`).Match(b) {
			t.Errorf("fixed %s missing from generate.py", k)
		}
	}
}
