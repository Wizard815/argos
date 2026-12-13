// Package objmesh reads the OBJ text a mesh-writing chat model (LLaMA-Mesh)
// answers with, and turns it into a GLB and a small preview picture.
package objmesh

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
)

// Mesh is triangles over shared vertices (0-based indices).
type Mesh struct {
	Verts [][3]float32
	Tris  [][3]int
}

// MaxVerts keeps a runaway answer from building a huge file.
const MaxVerts = 200000

// Parse reads v and f lines and ignores everything else (the model's chat
// around them, normals, texture coordinates). Polygons become triangle fans.
// Negative (relative) indices are allowed; faces naming missing vertices are
// dropped.
func Parse(text string) (*Mesh, error) {
	m := &Mesh{}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		f := strings.Fields(strings.TrimSpace(sc.Text()))
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "v":
			if len(f) < 4 {
				continue
			}
			var v [3]float32
			ok := true
			for i := 0; i < 3; i++ {
				x, err := strconv.ParseFloat(f[i+1], 32)
				if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
					ok = false
					break
				}
				v[i] = float32(x)
			}
			if ok {
				if len(m.Verts) >= MaxVerts {
					return nil, errors.New("the mesh has too many vertices")
				}
				m.Verts = append(m.Verts, v)
			}
		case "f":
			var idx []int
			for _, p := range f[1:] {
				s, _, _ := strings.Cut(p, "/")
				n, err := strconv.Atoi(s)
				if err != nil || n == 0 {
					idx = nil
					break
				}
				if n < 0 {
					n = len(m.Verts) + n + 1
				}
				if n < 1 || n > len(m.Verts) {
					idx = nil
					break
				}
				idx = append(idx, n-1)
			}
			for i := 2; i < len(idx); i++ {
				if idx[0] != idx[i-1] && idx[i-1] != idx[i] && idx[0] != idx[i] {
					m.Tris = append(m.Tris, [3]int{idx[0], idx[i-1], idx[i]})
				}
			}
		}
	}
	if len(m.Tris) == 0 {
		return nil, errors.New("the model's answer has no OBJ faces (no v and f lines)")
	}
	return m, nil
}

// bounds returns the centre and the largest side.
func (m *Mesh) bounds() (lo, hi [3]float32) {
	lo, hi = m.Verts[0], m.Verts[0]
	for _, v := range m.Verts {
		for i := 0; i < 3; i++ {
			lo[i] = min(lo[i], v[i])
			hi[i] = max(hi[i], v[i])
		}
	}
	return
}

func sub(a, b [3]float32) [3]float32 { return [3]float32{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func cross(a, b [3]float32) [3]float32 {
	return [3]float32{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func norm(a [3]float32) [3]float32 {
	l := float32(math.Sqrt(float64(a[0]*a[0] + a[1]*a[1] + a[2]*a[2])))
	if l == 0 {
		return [3]float32{0, 1, 0}
	}
	return [3]float32{a[0] / l, a[1] / l, a[2] / l}
}

// normalized is the mesh scaled to fit 1 unit, centred, standing on y=0.
func (m *Mesh) normalized() [][3]float32 {
	lo, hi := m.bounds()
	size := max(hi[0]-lo[0], hi[1]-lo[1], hi[2]-lo[2])
	if size == 0 {
		size = 1
	}
	c := [3]float32{(lo[0] + hi[0]) / 2, lo[1], (lo[2] + hi[2]) / 2}
	out := make([][3]float32, len(m.Verts))
	for i, v := range m.Verts {
		out[i] = [3]float32{(v[0] - c[0]) / size, (v[1] - c[1]) / size, (v[2] - c[2]) / size}
	}
	return out
}

// GLB writes flat-shaded triangles (each with its own corners and normal),
// grey, one unit tall at most.
func (m *Mesh) GLB() []byte {
	vs := m.normalized()
	var bin bytes.Buffer
	lo := [3]float32{math.MaxFloat32, math.MaxFloat32, math.MaxFloat32}
	hi := [3]float32{-math.MaxFloat32, -math.MaxFloat32, -math.MaxFloat32}
	for _, t := range m.Tris {
		for _, i := range t {
			for k := 0; k < 3; k++ {
				lo[k], hi[k] = min(lo[k], vs[i][k]), max(hi[k], vs[i][k])
			}
			binary.Write(&bin, binary.LittleEndian, vs[i])
		}
	}
	posLen := bin.Len()
	for _, t := range m.Tris {
		n := norm(cross(sub(vs[t[1]], vs[t[0]]), sub(vs[t[2]], vs[t[0]])))
		for k := 0; k < 3; k++ {
			binary.Write(&bin, binary.LittleEndian, n)
		}
	}
	count := len(m.Tris) * 3
	doc := map[string]any{
		"asset":  map[string]any{"version": "2.0", "generator": "argos objmesh"},
		"scene":  0,
		"scenes": []any{map[string]any{"nodes": []int{0}}},
		"nodes":  []any{map[string]any{"mesh": 0}},
		"meshes": []any{map[string]any{"primitives": []any{map[string]any{
			"attributes": map[string]int{"POSITION": 0, "NORMAL": 1}, "material": 0}}}},
		"materials": []any{map[string]any{"pbrMetallicRoughness": map[string]any{
			"baseColorFactor": []float64{0.75, 0.75, 0.75, 1}, "metallicFactor": 0, "roughnessFactor": 0.8}, "doubleSided": true}},
		"buffers":     []any{map[string]any{"byteLength": bin.Len()}},
		"bufferViews": []any{map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": posLen}, map[string]any{"buffer": 0, "byteOffset": posLen, "byteLength": bin.Len() - posLen}},
		"accessors": []any{
			map[string]any{"bufferView": 0, "componentType": 5126, "count": count, "type": "VEC3", "min": lo[:], "max": hi[:]},
			map[string]any{"bufferView": 1, "componentType": 5126, "count": count, "type": "VEC3"},
		},
	}
	js, _ := json.Marshal(doc)
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	for bin.Len()%4 != 0 {
		bin.WriteByte(0)
	}
	var out bytes.Buffer
	total := 12 + 8 + len(js) + 8 + bin.Len()
	binary.Write(&out, binary.LittleEndian, []uint32{0x46546C67, 2, uint32(total), uint32(len(js)), 0x4E4F534A})
	out.Write(js)
	binary.Write(&out, binary.LittleEndian, []uint32{uint32(bin.Len()), 0x004E4942})
	out.Write(bin.Bytes())
	return out.Bytes()
}

// Preview draws the mesh from the front-right, a little above, flat-shaded
// on a light background, as a square PNG.
func (m *Mesh) Preview(size int) []byte {
	vs := m.normalized()
	yaw, pitch := 0.6, 0.35
	cy, sy, cp, sp := float32(math.Cos(yaw)), float32(math.Sin(yaw)), float32(math.Cos(pitch)), float32(math.Sin(pitch))
	view := make([][3]float32, len(vs))
	for i, v := range vs {
		v[1] -= 0.5
		x := v[0]*cy + v[2]*sy
		z := -v[0]*sy + v[2]*cy
		y := v[1]*cp - z*sp
		z = v[1]*sp + z*cp
		view[i] = [3]float32{x, y, z}
	}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	bg := color.RGBA{236, 234, 228, 255}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = bg.R, bg.G, bg.B, 255
	}
	depth := make([]float32, size*size)
	for i := range depth {
		depth[i] = -math.MaxFloat32
	}
	// Fit what's drawn (not the unrotated box) into 85% of the picture.
	lo, hi := [2]float32{math.MaxFloat32, math.MaxFloat32}, [2]float32{-math.MaxFloat32, -math.MaxFloat32}
	for _, t := range m.Tris {
		for _, i := range t {
			lo[0], lo[1] = min(lo[0], view[i][0]), min(lo[1], view[i][1])
			hi[0], hi[1] = max(hi[0], view[i][0]), max(hi[1], view[i][1])
		}
	}
	span := max(hi[0]-lo[0], hi[1]-lo[1])
	if span == 0 {
		span = 1
	}
	scale := float32(size) * 0.85 / span
	mx, my := (lo[0]+hi[0])/2, (lo[1]+hi[1])/2
	light := norm([3]float32{0.4, 0.8, 0.6})
	px := func(v [3]float32) (float32, float32) {
		return float32(size)/2 + (v[0]-mx)*scale, float32(size)/2 - (v[1]-my)*scale
	}
	for _, t := range m.Tris {
		a, b, c := view[t[0]], view[t[1]], view[t[2]]
		n := norm(cross(sub(b, a), sub(c, a)))
		if n[2] < 0 {
			n = [3]float32{-n[0], -n[1], -n[2]}
		}
		l := 0.35 + 0.65*max(0, n[0]*light[0]+n[1]*light[1]+n[2]*light[2])
		col := color.RGBA{uint8(150 * l), uint8(160 * l), uint8(175 * l), 255}
		ax, ay := px(a)
		bx, by := px(b)
		cx, cy := px(c)
		area := (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
		if area == 0 {
			continue
		}
		x0, x1 := int(max(0, min(ax, bx, cx))), int(min(float32(size-1), max(ax, bx, cx)))
		y0, y1 := int(max(0, min(ay, by, cy))), int(min(float32(size-1), max(ay, by, cy)))
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				fx, fy := float32(x)+0.5, float32(y)+0.5
				w0 := ((bx-fx)*(cy-fy) - (by-fy)*(cx-fx)) / area
				w1 := ((cx-fx)*(ay-fy) - (cy-fy)*(ax-fx)) / area
				w2 := 1 - w0 - w1
				if w0 < 0 || w1 < 0 || w2 < 0 {
					continue
				}
				z := w0*a[2] + w1*b[2] + w2*c[2]
				if z > depth[y*size+x] {
					depth[y*size+x] = z
					img.SetRGBA(x, y, col)
				}
			}
		}
	}
	var buf bytes.Buffer
	png.Encode(&buf, img)
	return buf.Bytes()
}
