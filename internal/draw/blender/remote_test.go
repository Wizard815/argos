package blender

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// useFakeBlender makes this test binary stand in for Blender: run with the
// variable set, it does what mode says instead of the tests. A shell script
// would not start on Windows.
func useFakeBlender(t *testing.T, mode string) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARGOS_FAKE_BLENDER", mode)
	return bin
}

func TestMain(m *testing.M) {
	if mode := os.Getenv("ARGOS_FAKE_BLENDER"); mode != "" {
		os.Exit(fakeBlender(mode))
	}
	os.Exit(m.Run())
}

// fakeBlender writes front.png and model.glb for every variant in the job
// file, its last argument, or fails.
func fakeBlender(mode string) int {
	if mode == "fail" {
		fmt.Fprintln(os.Stderr, "boom")
		return 1
	}
	raw, err := os.ReadFile(os.Args[len(os.Args)-1])
	if err != nil {
		return 3
	}
	var job struct {
		Out      string    `json:"out"`
		Variants []Variant `json:"variants"`
	}
	if json.Unmarshal(raw, &job) != nil || len(job.Variants) == 0 {
		return 3
	}
	for i, v := range job.Variants {
		dir := filepath.Join(job.Out, v.ID)
		if os.MkdirAll(dir, 0o755) != nil ||
			os.WriteFile(filepath.Join(dir, "front.png"), []byte("png "+v.ID), 0o644) != nil ||
			os.WriteFile(filepath.Join(dir, "model.glb"), []byte("glb"), 0o644) != nil {
			return 4
		}
		fmt.Printf("DTA-PROGRESS %d/%d\n", i+1, len(job.Variants))
	}
	return 0
}

func TestBlender_RemoteWorkerRoundTrip(t *testing.T) {
	dir := t.TempDir()
	bin := useFakeBlender(t, "ok")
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
