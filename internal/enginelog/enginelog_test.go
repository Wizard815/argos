package enginelog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setup(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	SetDir(dir)
	ResetMarkerCache()
	t.Cleanup(func() { SetDir(""); ResetMarkerCache() })
	return dir
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestEngineLog_OffWhenNoDir(t *testing.T) {
	SetDir("")
	t.Cleanup(func() { SetDir("") })
	w := Start("m", nil, []string{"llama-server"}, nil)
	if w != nil {
		t.Fatalf("expected nil writer when off")
	}
	// a nil writer is safe to use
	if n, err := w.Write([]byte("x")); n != 1 || err != nil {
		t.Fatalf("nil writer: %d %v", n, err)
	}
	w.Close(nil, false)
}

func TestEngineLog_HeaderOutputFooter(t *testing.T) {
	dir := setup(t)
	w := Start("qwen-8b", []string{"q8"},
		[]string{"/app/bin/remote-llama", "rocm", "--port", "5801", "--api-key", "s3cr3t", "-m", "/app/models/x.gguf", "--split-mode", "row"},
		[]string{"HIP_VISIBLE_DEVICES=1", "HF_TOKEN=hf_abc", "REMOTE_SSH_KEY=/run/secrets/k", "PLAIN=ok"})
	path := w.Path()
	if filepath.Dir(path) != filepath.Join(dir, CategoryModel) {
		t.Fatalf("log not in model/: %s", path)
	}
	// the header is on disk before any output
	head := read(t, path)
	for _, want := range []string{"#argos category: model", "#argos model: qwen-8b", "#argos gpus: HIP_VISIBLE_DEVICES=1 --split-mode=row",
		"--api-key [redacted]", "HF_TOKEN=[redacted]", "REMOTE_SSH_KEY=[redacted]", "PLAIN=ok", "#argos ---"} {
		if !strings.Contains(head, want) {
			t.Errorf("header lacks %q:\n%s", want, head)
		}
	}
	if strings.Contains(head, "s3cr3t") || strings.Contains(head, "hf_abc") {
		t.Errorf("secret in header:\n%s", head)
	}
	_, _ = w.Write([]byte("load_tensors: done\nmain: server is listening\n"))
	// unbuffered: the output is in the file at once, before any close
	if !strings.Contains(read(t, path), "server is listening") {
		t.Fatalf("output not written through")
	}
	w.Close(nil, true)
	body := read(t, path)
	for _, want := range []string{"#argos ended: ", "#argos exit: exit status 0", "#argos stopped_by_argos: yes"} {
		if !strings.Contains(body, want) {
			t.Errorf("footer lacks %q:\n%s", want, body)
		}
	}
	if IsOpen(path) {
		t.Errorf("file still registered open after Close")
	}
}

func TestEngineLog_DescribeExitSignal(t *testing.T) {
	cmd := exec.Command("sh", "-c", "kill -9 $$")
	err := cmd.Run()
	want := "signal: killed"
	if runtime.GOOS == "windows" {
		want = "exit status " // no signals there: a killed process only has an exit code
	}
	if got := DescribeExit(err); !strings.HasPrefix(got, want) {
		t.Errorf("got %q", got)
	}
	cmd = exec.Command("sh", "-c", "exit 3")
	if got := DescribeExit(cmd.Run()); got != "exit status 3" {
		t.Errorf("got %q", got)
	}
	if got := DescribeExit(errors.New("boom")); got != "error: boom" {
		t.Errorf("got %q", got)
	}
}

func TestEngineLog_PruneKeepsNewestAndOpen(t *testing.T) {
	dir := setup(t)
	cat := filepath.Join(dir, CategoryModel)
	_ = os.MkdirAll(cat, 0o755)
	// an old file that is still being written: never deleted
	old := Start("old", nil, []string{"x"}, nil)
	oldPath := old.Path()
	for i := 0; i < 7; i++ {
		w := Start("m", nil, []string{"x"}, nil)
		w.Close(nil, false)
		time.Sleep(2 * time.Millisecond) // names carry milliseconds
	}
	entries, _ := os.ReadDir(cat)
	if len(entries) != Keep()+1 {
		t.Fatalf("want %d files (5 newest + the open one), got %d", Keep()+1, len(entries))
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("the open file was pruned: %v", err)
	}
	old.Close(nil, false)
}

func writeMarker(t *testing.T, dir, kind, run string, models []string) string {
	t.Helper()
	_ = os.MkdirAll(filepath.Join(dir, ".active"), 0o755)
	_ = os.MkdirAll(filepath.Join(dir, kind), 0o755)
	path := filepath.Join(dir, kind, run+".log")
	if err := os.WriteFile(path, []byte("#argos engine-log v1\n#argos ---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(Marker{Kind: kind, RunID: run, Models: models, Path: path})
	if err := os.WriteFile(filepath.Join(dir, ".active", run+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	ResetMarkerCache()
	return path
}

func TestEngineLog_StartedForARunWritesOnlyThere(t *testing.T) {
	dir := setup(t)
	run := writeMarker(t, dir, CategoryChecklist, "cl-1", []string{"q8"}) // matched by alias
	w := Start("qwen-8b", []string{"q8"}, []string{"llama-server"}, []string{"HIP_VISIBLE_DEVICES=0"})
	if w.Path() != "" {
		t.Fatalf("an engine started for a checklist should not open a model/ file")
	}
	_, _ = w.Write([]byte("line one\nhalf "))
	_, _ = w.Write([]byte("line\n"))
	w.Close(errors.New("x"), false)
	got := read(t, run)
	for _, want := range []string{"[argos] engine qwen-8b started", "[qwen-8b] line one\n", "[qwen-8b] half line\n", "exited (error: x)"} {
		if !strings.Contains(got, want) {
			t.Errorf("run file lacks %q:\n%s", want, got)
		}
	}
}

func TestEngineLog_AttachesToRunAndBack(t *testing.T) {
	dir := setup(t)
	w := Start("m1", nil, []string{"llama-server"}, nil)
	primary := w.Path()
	_, _ = w.Write([]byte("before\n"))
	run := writeMarker(t, dir, CategoryBench, "bench-1", []string{"m1"})
	_, _ = w.Write([]byte("during\n"))
	_ = os.Remove(filepath.Join(dir, ".active", "bench-1.json"))
	ResetMarkerCache()
	_, _ = w.Write([]byte("after\n"))
	w.Close(nil, false)
	p := read(t, primary)
	for _, want := range []string{"before\n", "during\n", "after\n"} {
		if !strings.Contains(p, want) {
			t.Errorf("model log lacks %q", want)
		}
	}
	r := read(t, run)
	if !strings.Contains(r, "[m1] during\n") || strings.Contains(r, "after") || strings.Contains(r, "before") {
		t.Errorf("run file should hold only the run's window:\n%s", r)
	}
	if !strings.Contains(r, "attached (already running)") || !strings.Contains(r, "detached (run ended)") {
		t.Errorf("attach/detach notes missing:\n%s", r)
	}
}

func TestEngineLog_MarkerCannotPointOutside(t *testing.T) {
	dir := setup(t)
	_ = os.MkdirAll(filepath.Join(dir, ".active"), 0o755)
	outside := filepath.Join(t.TempDir(), "evil.log")
	b, _ := json.Marshal(Marker{Kind: CategoryBench, RunID: "x", Models: []string{"m"}, Path: outside})
	_ = os.WriteFile(filepath.Join(dir, ".active", "x.json"), b, 0o644)
	ResetMarkerCache()
	w := Start("m", nil, []string{"llama-server"}, nil)
	_, _ = w.Write([]byte("hello\n"))
	w.Close(nil, false)
	if _, err := os.Stat(outside); err == nil {
		t.Fatalf("engine wrote outside the log dir")
	}
	if w.Path() == "" || !strings.Contains(read(t, filepath.Join(dir, CategoryModel, firstFile(t, filepath.Join(dir, CategoryModel)))), "hello") {
		t.Fatalf("output should have gone to model/")
	}
}

func firstFile(t *testing.T, dir string) string {
	e, err := os.ReadDir(dir)
	if err != nil || len(e) == 0 {
		t.Fatalf("no file in %s", dir)
	}
	return e[0].Name()
}

func TestEngineLog_RedactArgs(t *testing.T) {
	got := RedactArgs([]string{"llama-server", "--api-key=abc", "--hf-token", "zzhidden", "--model-url", "https://u:pw@host/x", "KEY=1", "--port", "8080"})
	for _, bad := range []string{"abc", "zzhidden", "pw@"} {
		if strings.Contains(got, bad) {
			t.Errorf("%q leaked in %s", bad, got)
		}
	}
	if !strings.Contains(got, "--port 8080") || !strings.Contains(got, "https://u:[redacted]@host/x") {
		t.Errorf("unexpected: %s", got)
	}
}

func TestEngineLog_TrimKeepsHeaderAndNewestHalf(t *testing.T) {
	dir := setup(t)
	old := MaxFileBytes
	MaxFileBytes = 4096
	t.Cleanup(func() { MaxFileBytes = old })
	w := Start("chatty", nil, []string{"llama-server"}, nil)
	for i := 0; i < 200; i++ {
		_, _ = w.Write([]byte(fmt.Sprintf("line %03d of output\n", i)))
	}
	w.Close(nil, false)
	s := read(t, w.Path())
	if !strings.HasPrefix(s, "#argos engine-log v1\n") || !strings.Contains(s, "#argos model: chatty") {
		t.Fatalf("header lost:\n%s", s)
	}
	if !strings.Contains(s, "older output cut here") || !strings.Contains(s, "line 199 of output") || strings.Contains(s, "line 000 of output") {
		t.Fatalf("expected the newest lines kept and the oldest cut:\n%s", s)
	}
	if !strings.Contains(s, "#argos exit: exit status 0") {
		t.Fatalf("footer missing after trim")
	}
	if int64(len(s)) > MaxFileBytes+512 {
		t.Fatalf("file not trimmed: %d bytes", len(s))
	}
	if m, _ := filepath.Glob(filepath.Join(dir, CategoryModel, "*.trim")); len(m) != 0 {
		t.Fatalf("temp file left: %v", m)
	}
}
