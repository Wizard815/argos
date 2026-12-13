// Package space lists the generator's settings and maps them to and from
// the unit cube the taste model works in.
//
// The names and defaults here must match DEFAULTS in blender/generate.py.
package space

import (
	"math"
	"math/rand"
)

// Kind says how a setting's value is rounded.
type Kind string

const (
	Float  Kind = "float"
	Int    Kind = "int"
	Choice Kind = "choice"
)

// Param is one generator setting.
type Param struct {
	Name    string   `json:"name"`
	Label   string   `json:"label"`
	Help    string   `json:"help"`
	Group   string   `json:"group"`
	Kind    Kind     `json:"kind"`
	Min     float64  `json:"min"`
	Max     float64  `json:"max"`
	Default float64  `json:"default"`
	Options []string `json:"options,omitempty"` // Choice labels, value = index
}

// Params is the search space, in a fixed order. The order is the vector
// layout used by the taste model, so only ever append.
var Params = []Param{
	{"inflate", "Thickness", "How thick the model is from front to back. Low is flat like a cookie, 1 is about as thick as it is wide, high is extra fat.", "shape", Float, 0.3, 1.4, 0.9, nil},
	{"puff", "Roundness", "The shape of the bulge. Low gives a flat front with rounded edges, like a pillow. High gives a dome, like a ball.", "shape", Float, 0.3, 1.0, 0.8, nil},
	{"back_depth", "Back depth", "How far the back sticks out. 1 is the same as the front, lower makes a flatter back.", "shape", Float, 0.4, 1.2, 0.9, nil},
	{"height_smooth", "Soften shape", "Smooths out lumps in the shape. Higher is softer and blobbier, 0 keeps every bump.", "shape", Int, 0, 10, 3, nil},
	{"mesh_smooth", "Smooth mesh", "Polishes the surface. Higher hides the little stair-steps from the pixels but softens sharp corners.", "shape", Int, 0, 8, 2, nil},
	{"lowpoly", "Low poly", "Cuts down the number of faces. 0 keeps it smooth and detailed, high gives a chunky, blocky low-poly look (good for retro games).", "shape", Float, 0, 0.95, 0, nil},
	{"flat_shading", "Faceted", "Smooth hides the faces. Faceted shows each flat face, like a cut gem. Looks best with Low poly turned up.", "shape", Choice, 0, 1, 0, []string{"smooth", "faceted"}},
	{"width", "Width", "Makes the model wider or thinner. 1 is as drawn.", "shape", Float, 0.7, 1.4, 1.0, nil},
	{"top_scale", "Head size", "Grows the top of the model more than the bottom. Above 1 gives big heads (cute, chibi), below 1 gives small heads. 1 is as drawn.", "shape", Float, 0.8, 1.5, 1.0, nil},
	{"detail", "Detail", "How finely your drawing is read. Higher keeps thin parts like fingers and horns but is slower. Too low and thin parts vanish.", "shape", Int, 64, 200, 120, nil},
	{"color_mode", "Colours", "As drawn uses your colours. Fill blanks keeps your colours and paints white areas with the palette below. Recolour all paints every area with the palette.", "colour", Choice, 0, 2, 1, []string{"as drawn", "fill blanks", "recolour all"}},
	{"hue", "Palette hue", "The main colour of the palette, around the colour wheel: 0 red, 0.15 yellow, 0.33 green, 0.5 cyan, 0.66 blue, 0.83 purple.", "colour", Float, 0, 1, 0.3, nil},
	{"hue_spread", "Palette spread", "How different the palette colours are from each other. 0 is all one colour, high is a rainbow.", "colour", Float, 0, 0.5, 0.15, nil},
	{"saturation", "Palette vividness", "How vivid the palette colours are. Low is greyish, high is bright and bold.", "colour", Float, 0.1, 1, 0.6, nil},
	{"value", "Palette brightness", "How light the palette colours are. Low is dark, high is light.", "colour", Float, 0.3, 1, 0.85, nil},
	{"hue_shift", "Hue shift", "Swaps every colour for another, including yours. 0 is no change; small moves turn green to teal, big moves turn green to pink.", "colour", Float, -0.5, 0.5, 0, nil},
	{"color_sat", "Colour strength", "How vivid all colours are, yours included. 0 is black and white, 1 as drawn, above 1 extra bold.", "colour", Float, 0, 1.6, 1, nil},
	{"posterize", "Posterize", "Fewer shades for a flat, cartoon or pixel-art look. 0 is off; 2 to 4 is very flat, 8 is barely changed.", "colour", Int, 0, 8, 0, nil},
	{"outline", "Lines", "Your drawn lines on the model. 0 hides them, 1 keeps them as drawn, 2 makes them thicker and darker.", "colour", Float, 0, 2, 1, nil},
	{"back_style", "Back", "What the back looks like. Mirror front copies the front (so the face shows on the back too). Plain uses the same colours without lines or faces.", "colour", Choice, 0, 1, 1, []string{"mirror front", "plain"}},
	{"roughness", "Shine", "Low is shiny like plastic, high is dull like clay.", "colour", Float, 0.1, 1, 0.7, nil},
	{"bone_len", "Bone length", "How long each bone is. Short bones give more bones and bendier limbs; long bones give fewer, stiffer ones.", "rig", Int, 8, 40, 18, nil},
	{"prune", "Skip small bumps", "Small bumps shorter than this get no bone of their own. Raise it if tiny bumps get bones; lower it if short parts like ears or fingers get none.", "rig", Int, 2, 20, 6, nil},
	{"parts", "Parts", "0 puffs up the whole outline as one balloon. 1 makes each area your lines close off (head, body, each arm) round on its own, so a head looks like a ball.", "shape", Float, 0, 1, 0.7, nil},
}

// Fixed settings that the search never changes; a project can still set them.
var Fixed = map[string]float64{
	"threshold": 0.25,
	"rig":       1,
}

// Dim is the length of a settings vector.
func Dim() int { return len(Params) }

// Index returns a setting's position, or -1.
func Index(name string) int {
	for i, p := range Params {
		if p.Name == name {
			return i
		}
	}
	return -1
}

// Defaults returns the default settings.
func Defaults() map[string]float64 {
	m := map[string]float64{}
	for _, p := range Params {
		m[p.Name] = p.Default
	}
	return m
}

// Clamp rounds and clamps one value to its setting's range.
func (p Param) Clamp(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		v = p.Default
	}
	v = math.Max(p.Min, math.Min(p.Max, v))
	if p.Kind != Float {
		v = math.Round(v)
	} else {
		v = math.Round(v*1000) / 1000
	}
	return v
}

// ToVec maps settings to [0,1]^Dim. Missing settings use the default.
func ToVec(m map[string]float64) []float64 {
	x := make([]float64, len(Params))
	for i, p := range Params {
		v, ok := m[p.Name]
		if !ok {
			v = p.Default
		}
		v = p.Clamp(v)
		if p.Max > p.Min {
			x[i] = (v - p.Min) / (p.Max - p.Min)
		}
	}
	return x
}

// FromVec maps a unit-cube vector back to rounded settings.
func FromVec(x []float64) map[string]float64 {
	m := map[string]float64{}
	for i, p := range Params {
		u := 0.5
		if i < len(x) {
			u = math.Max(0, math.Min(1, x[i]))
		}
		m[p.Name] = p.Clamp(p.Min + u*(p.Max-p.Min))
	}
	return m
}

// Random returns a uniform random vector.
func Random(rng *rand.Rand) []float64 {
	x := make([]float64, len(Params))
	for i := range x {
		x[i] = rng.Float64()
	}
	return x
}

// Mutate returns a copy of x nudged by Gaussian noise. Each coordinate
// moves with probability rate, so children stay recognisable.
func Mutate(x []float64, sigma, rate float64, rng *rand.Rand) []float64 {
	y := append([]float64(nil), x...)
	moved := false
	for i := range y {
		if rng.Float64() < rate {
			y[i] = math.Max(0, math.Min(1, y[i]+rng.NormFloat64()*sigma))
			moved = true
		}
	}
	if !moved && len(y) > 0 {
		i := rng.Intn(len(y))
		y[i] = math.Max(0, math.Min(1, y[i]+rng.NormFloat64()*sigma))
	}
	return y
}

// ApplyLocks overwrites locked settings in a vector.
func ApplyLocks(x []float64, locks map[string]float64) []float64 {
	if len(locks) == 0 {
		return x
	}
	locked := ToVec(locks)
	for i, p := range Params {
		if _, ok := locks[p.Name]; ok {
			x[i] = locked[i]
		}
	}
	return x
}

// Valid reports whether name is a searchable setting.
func Valid(name string) bool { return Index(name) >= 0 }
