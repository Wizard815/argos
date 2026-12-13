package objmesh

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image/png"
	"testing"
)

const cube = `Here is a box:
v 0 0 0
v 10 0 0
v 10 10 0
v 0 10 0
v 0 0 10
v 10 0 10
v 10 10 10
v 0 10 10
f 1 2 3 4
f 5 6 7 8
f 1 2 6 5
f 2 3 7 6
f 3/1 4/2 8/3 7/4
f -8 -4 -1 -5
f 1 1 2
f 1 2 99
done`

func TestObjmesh_ParseFansAndDropsBadFaces(t *testing.T) {
	m, err := Parse(cube)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Verts) != 8 || len(m.Tris) != 12 {
		t.Fatalf("verts %d tris %d", len(m.Verts), len(m.Tris))
	}
	if _, err := Parse("no mesh here, sorry"); err == nil {
		t.Fatal("want an error without faces")
	}
}

func TestObjmesh_GLBHeaderAndJSON(t *testing.T) {
	m, _ := Parse(cube)
	g := m.GLB()
	var h [5]uint32
	binary.Read(bytes.NewReader(g), binary.LittleEndian, &h)
	if h[0] != 0x46546C67 || h[1] != 2 || int(h[2]) != len(g) || h[4] != 0x4E4F534A || h[3]%4 != 0 {
		t.Fatalf("header %v len %d", h, len(g))
	}
	var doc map[string]any
	if err := json.Unmarshal(g[20:20+h[3]], &doc); err != nil {
		t.Fatal(err)
	}
	acc := doc["accessors"].([]any)[0].(map[string]any)
	if acc["count"].(float64) != 36 {
		t.Fatalf("count %v", acc["count"])
	}
	mx := acc["max"].([]any)
	if mx[1].(float64) != 1 {
		t.Fatalf("not scaled to one unit: %v", mx)
	}
}

func TestObjmesh_PreviewIsAPNG(t *testing.T) {
	m, _ := Parse(cube)
	img, err := png.Decode(bytes.NewReader(m.Preview(128)))
	if err != nil || img.Bounds().Dx() != 128 {
		t.Fatalf("png %v %v", err, img)
	}
	r, _, _, _ := img.At(64, 64).RGBA()
	if r>>8 == 236 {
		t.Fatal("the middle is background: nothing drawn")
	}
}
