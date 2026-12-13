package blender

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeBlender writes front.png and model.glb for every variant in the job file.
const fakeBlender = `#!/bin/sh
for a in "$@"; do job="$a"; done
python3 - "$job" <<'PY'
import json, os, sys
j = json.load(open(sys.argv[1]))
for v in j["variants"]:
    d = os.path.join(j["out"], v["id"]); os.makedirs(d, exist_ok=True)
    open(os.path.join(d, "front.png"), "wb").write(b"png " + v["id"].encode())
    open(os.path.join(d, "model.glb"), "wb").write(b"glb")
PY
`

func TestBlender_RemoteWorkerRoundTrip(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "blender")
	os.WriteFile(bin, []byte(fakeBlender), 0o755)
	wk := &Worker{Exec: &Exec{Binary: bin, WorkDir: filepath.Join(dir, "w")}, Token: "t0k", Dir: dir}
	ts := httptest.NewServer(wk.Handler())
	defer ts.Close()

	drawing := filepath.Join(dir, "d.png")
	os.WriteFile(drawing, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...), 0o644)
	out := filepath.Join(dir, "out")
	job := Job{Drawing: drawing, Out: out, Variants: []Variant{{ID: "v1"}, {ID: "v2"}}}
	if err := (&Remote{URL: ts.URL, Token: "nope"}).Run(context.Background(), job, nil); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("wrong token: %v", err)
	}
	if err := (&Remote{URL: ts.URL, Token: "t0k"}).Run(context.Background(), job, nil); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "v2", "front.png")); string(b) != "png v2" {
		t.Errorf("front.png = %q", b)
	}
	if _, err := os.Stat(filepath.Join(out, "v1", "model.glb")); err != nil {
		t.Error(err)
	}
}

func TestBlender_UntarKeepsToAskedVariants(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	for _, id := range []string{"v1", "evil"} {
		os.MkdirAll(filepath.Join(src, id), 0o755)
		os.WriteFile(filepath.Join(src, id, "front.png"), []byte(id), 0o644)
	}
	var buf strings.Builder
	pr, pw := ioPipe()
	go func() { Tar(pw, src, []Variant{{ID: "v1"}, {ID: "evil"}}); pw.Close() }()
	if err := Untar(pr, out, []Variant{{ID: "v1"}}); err != nil {
		t.Fatal(err)
	}
	_ = buf
	if _, err := os.Stat(filepath.Join(out, "evil")); err == nil {
		t.Error("a variant nobody asked for was written")
	}
	if _, err := os.Stat(filepath.Join(out, "v1", "front.png")); err != nil {
		t.Error(err)
	}
}

func ioPipe() (*os.File, *os.File) {
	r, w, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	return r, w
}
