package blender

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestBlender_ParseProgress(t *testing.T) {
	cases := map[string][3]int{"DTA-PROGRESS 3/12": {3, 12, 1}, "  DTA-PROGRESS 1/1 ": {1, 1, 1},
		"DTA-PROGRESS x/2": {0, 0, 0}, "Saved: foo": {0, 0, 0}}
	for in, want := range cases {
		d, n, ok := parseProgress(in)
		if d != want[0] || n != want[1] || ok != (want[2] == 1) {
			t.Errorf("%q: %d %d %v", in, d, n, ok)
		}
	}
}

// A stand-in "blender" shell script checks the arguments and progress path.
func TestBlender_ExecWithStandIn(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "blender")
	os.WriteFile(fake, []byte("#!/bin/sh\nfor a; do last=$a; done\ngrep -q '\"v1\"' \"$last\" || exit 3\necho DTA-PROGRESS 1/1\n"), 0o755)
	e := &Exec{Binary: fake, WorkDir: filepath.Join(dir, "work"), Timeout: 10 * time.Second}
	var got []int
	err := e.Run(context.Background(), Job{Drawing: "d.png", Out: dir, Variants: []Variant{{ID: "v1"}}},
		func(d, n int) { got = append(got, d, n) })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != 1 {
		t.Errorf("progress %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "work", "generate.py")); len(b) == 0 {
		t.Errorf("script not written")
	}
}

func TestBlender_ExecReportsFailure(t *testing.T) {
	dir := t.TempDir()
	fake := filepath.Join(dir, "blender")
	os.WriteFile(fake, []byte("#!/bin/sh\necho boom >&2\nexit 1\n"), 0o755)
	e := &Exec{Binary: fake, WorkDir: dir}
	if err := e.Run(context.Background(), Job{}, nil); err == nil {
		t.Fatal("expected error")
	}
}

// TestBlender_RealRun runs the real generator when DTA_BLENDER points at a
// Blender binary: DTA_BLENDER=/opt/blender/blender go test ./internal/blender
func TestBlender_RealRun(t *testing.T) {
	bin := os.Getenv("DTA_BLENDER")
	if bin == "" {
		t.Skip("set DTA_BLENDER to run Blender")
	}
	if _, err := exec.LookPath(bin); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	drawing, _ := filepath.Abs("../../demo/goblin-lines.png")
	e := &Exec{Binary: bin, WorkDir: filepath.Join(dir, "work"), Timeout: 5 * time.Minute}
	job := Job{Drawing: drawing, Out: dir, Size: 96, Exports: []string{"glb"}, Variants: []Variant{
		{ID: "plain", Params: map[string]float64{}},
		{ID: "chunky", Params: map[string]float64{"lowpoly": 0.9, "flat_shading": 1, "color_mode": 2, "posterize": 3}},
	}}
	if err := e.Run(context.Background(), job, nil); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"plain", "chunky"} {
		var info struct {
			OK    bool   `json:"ok"`
			Error string `json:"error"`
			Bones int    `json:"bones"`
			Faces int    `json:"faces"`
		}
		b, err := os.ReadFile(filepath.Join(dir, id, "info.json"))
		if err != nil {
			t.Fatal(err)
		}
		json.Unmarshal(b, &info)
		if !info.OK {
			t.Fatalf("%s failed: %s", id, info.Error)
		}
		if info.Bones < 8 || info.Faces < 100 {
			t.Errorf("%s: %d bones, %d faces", id, info.Bones, info.Faces)
		}
		for _, f := range []string{"model.glb", "front.png", "back.png"} {
			if st, err := os.Stat(filepath.Join(dir, id, f)); err != nil || st.Size() == 0 {
				t.Errorf("%s/%s missing", id, f)
			}
		}
	}
}
