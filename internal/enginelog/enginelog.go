// Package enginelog writes every engine process's output (llama-server,
// whisper-server, ... including the ones remote-llama runs over SSH) to a file
// on persistent disk, so a host reset loses about a second of it, not the
// RAM-disk docker log of the last half hour.
//
// Layout, under ARGOS_ENGINE_LOG_DIR (unset = off):
//
//	model/      one file per engine process started for ordinary requests
//	bench/      benchmark runs (written by the builder)
//	checklist/  checklist runs (written by the builder)
//	.active/    markers the builder drops while a benchmark or checklist runs
//	            against an engine model: {"kind","run_id","models","path"}
//
// While a marker names a model, its engine's output lines are also appended to
// the marker's run file (prefixed with the model id), so a benchmark or
// checklist log holds the engine output of its own window. An engine started
// while such a run is active writes only there, so the model/ set keeps the
// last starts for ordinary requests.
//
// Each file starts with "#argos key: value" header lines and a "#argos ---"
// line; a clean end adds "#argos ended:" and "#argos exit:" lines. A file
// without them was never closed: still running, or Argos/the host went down.
// The engine keeps the newest ARGOS_ENGINE_LOG_KEEP (default 5) files in
// model/ and never deletes one it still writes.
package enginelog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	CategoryModel     = "model"
	CategoryBench     = "bench"
	CategoryChecklist = "checklist"

	// SyncInterval is how often written files are fsynced: the most output a
	// host reset can lose.
	SyncInterval = time.Second
	// markerRefresh is how stale the view of .active/ may get.
	markerRefresh = time.Second
)

// MaxFileBytes caps one file, so a chatty engine that runs for weeks cannot
// fill the cache pool. Past it the model/ file keeps its header and its newest
// half (the end is what explains a crash); a run file stops growing.
var MaxFileBytes int64 = 1 << 30

var dirOverride atomic.Pointer[string]

// SetDir overrides ARGOS_ENGINE_LOG_DIR ("" = off); tests use it.
func SetDir(dir string) { dirOverride.Store(&dir) }

// Dir is the log root, or "" when engine logs are off.
func Dir() string {
	if d := dirOverride.Load(); d != nil {
		return *d
	}
	return os.Getenv("ARGOS_ENGINE_LOG_DIR")
}

// Keep is how many files each category holds.
func Keep() int {
	if n, err := strconv.Atoi(os.Getenv("ARGOS_ENGINE_LOG_KEEP")); err == nil && n > 0 {
		return n
	}
	return 5
}

// ----- the open-file registry and the fsync loop ----------------------------

type syncFile struct {
	f     *os.File
	dirty atomic.Bool
	size  atomic.Int64
}

var (
	openMu    sync.Mutex
	openFiles = map[string]*syncFile{} // path -> file, every file this process writes
	syncOnce  sync.Once
)

func startSyncer() {
	syncOnce.Do(func() {
		go func() {
			t := time.NewTicker(SyncInterval)
			defer t.Stop()
			for range t.C {
				syncDirty()
			}
		}()
	})
}

func syncDirty() {
	openMu.Lock()
	files := make([]*syncFile, 0, len(openFiles))
	for _, sf := range openFiles {
		files = append(files, sf)
	}
	openMu.Unlock()
	for _, sf := range files {
		if sf.dirty.Swap(false) {
			_ = sf.f.Sync()
		}
	}
}

func openAppend(path string) (*syncFile, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	sf := &syncFile{f: f}
	if st, err := f.Stat(); err == nil {
		sf.size.Store(st.Size())
	}
	openMu.Lock()
	openFiles[path] = sf
	openMu.Unlock()
	startSyncer()
	return sf, nil
}

func (sf *syncFile) write(b []byte) {
	if len(b) == 0 {
		return
	}
	n, _ := sf.f.Write(b)
	sf.size.Add(int64(n))
	sf.dirty.Store(true)
}

func closeFile(path string, sf *syncFile) {
	openMu.Lock()
	if openFiles[path] == sf {
		delete(openFiles, path)
	}
	openMu.Unlock()
	_ = sf.f.Sync()
	_ = sf.f.Close()
}

// IsOpen reports whether this process still writes path.
func IsOpen(path string) bool {
	openMu.Lock()
	defer openMu.Unlock()
	_, ok := openFiles[path]
	return ok
}

// ----- markers --------------------------------------------------------------

// Marker is a benchmark or checklist run the builder has going against engine
// models.
type Marker struct {
	Kind   string   `json:"kind"`
	RunID  string   `json:"run_id"`
	Models []string `json:"models"`
	Path   string   `json:"path"`
}

var (
	markerMu   sync.Mutex
	markerAt   time.Time
	markerDir  string
	markerList []Marker
)

// activeMarkers is .active/ as of at most markerRefresh ago.
func activeMarkers(dir string) []Marker {
	markerMu.Lock()
	defer markerMu.Unlock()
	if dir == markerDir && time.Since(markerAt) < markerRefresh {
		return markerList
	}
	markerDir, markerAt, markerList = dir, time.Now(), nil
	entries, err := os.ReadDir(filepath.Join(dir, ".active"))
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, ".active", e.Name()))
		if err != nil {
			continue
		}
		var m Marker
		if json.Unmarshal(b, &m) != nil || m.RunID == "" {
			continue
		}
		// only a file in the run's own category folder: a marker cannot point
		// the engine at an arbitrary path
		if m.Kind != CategoryBench && m.Kind != CategoryChecklist {
			continue
		}
		p := filepath.Clean(m.Path)
		if filepath.Dir(p) != filepath.Join(dir, m.Kind) || !strings.HasSuffix(p, ".log") {
			continue
		}
		m.Path = p
		markerList = append(markerList, m)
	}
	return markerList
}

// ResetMarkerCache drops the cached view of .active/ (tests).
func ResetMarkerCache() {
	markerMu.Lock()
	markerAt = time.Time{}
	markerMu.Unlock()
}

// ----- one engine process ---------------------------------------------------

// Writer is the io.Writer an engine's stdout and stderr go through. It never
// returns an error: a full disk must not break the engine's pipe.
type Writer struct {
	mu      sync.Mutex
	dir     string
	model   string
	names   map[string]bool
	started time.Time
	command string
	env     string
	gpus    string

	primary     *syncFile
	primaryPath string
	headerLen   int64
	firstRun    string // the run the output went to before the primary file was opened

	pending []byte               // a partial line, held for the run files
	tees    map[string]*syncFile // run file path -> file
	teeRun  map[string]string    // run file path -> run id
	closed  bool
}

// Start opens the log of an engine process that is about to start. It returns
// nil (a valid, do-nothing Writer) when engine logs are off.
func Start(model string, aliases, args, env []string) *Writer {
	dir := Dir()
	if dir == "" {
		return nil
	}
	w := &Writer{
		dir:     dir,
		model:   model,
		names:   map[string]bool{model: true},
		started: time.Now(),
		command: RedactArgs(args),
		env:     RedactEnv(env),
		gpus:    GPUs(args, env),
		tees:    map[string]*syncFile{},
		teeRun:  map[string]string{},
	}
	for _, a := range aliases {
		w.names[a] = true
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	runs := w.matching()
	if len(runs) == 0 {
		w.openPrimary("")
	}
	for _, m := range runs {
		w.attach(m, "started")
	}
	return w
}

func (w *Writer) matching() []Marker {
	var out []Marker
	for _, m := range activeMarkers(w.dir) {
		for _, n := range m.Models {
			if w.names[n] {
				out = append(out, m)
				break
			}
		}
	}
	return out
}

func (w *Writer) headerLines(category, note string) string {
	var b strings.Builder
	line := func(k, v string) { fmt.Fprintf(&b, "#argos %s: %s\n", k, oneLine(v)) }
	b.WriteString("#argos engine-log v1\n")
	line("category", category)
	line("model", w.model)
	line("started", w.started.UTC().Format(time.RFC3339Nano))
	line("started_unix", strconv.FormatFloat(float64(w.started.UnixNano())/1e9, 'f', 3, 64))
	line("command", w.command)
	line("env", w.env)
	line("gpus", w.gpus)
	line("boot_id", BootID())
	line("writer", fmt.Sprintf("argos-engine pid %d", os.Getpid()))
	if note != "" {
		line("note", note)
	}
	b.WriteString("#argos ---\n")
	return b.String()
}

func (w *Writer) openPrimary(note string) {
	cat := filepath.Join(w.dir, CategoryModel)
	if err := os.MkdirAll(cat, 0o755); err != nil {
		return
	}
	path := filepath.Join(cat, FileName(w.started, w.model))
	sf, err := openAppend(path)
	if err != nil {
		return
	}
	w.primary, w.primaryPath = sf, path
	head := w.headerLines(CategoryModel, note)
	w.headerLen = int64(len(head))
	sf.write([]byte(head))
	_ = sf.f.Sync() // the header is on disk before the engine prints a thing
	Prune(cat, Keep())
}

func (w *Writer) attach(m Marker, how string) {
	sf, err := openAppend(m.Path)
	if err != nil {
		return
	}
	w.tees[m.Path], w.teeRun[m.Path] = sf, m.RunID
	if w.firstRun == "" {
		w.firstRun = m.Kind + " run " + m.RunID
	}
	sf.write([]byte(fmt.Sprintf("[argos] engine %s %s at %s: gpus %s; command: %s; env: %s\n",
		w.model, how, time.Now().UTC().Format(time.RFC3339), oneLine(w.gpus), oneLine(w.command), oneLine(w.env))))
}

func (w *Writer) detach(path, why string) {
	sf := w.tees[path]
	if sf == nil {
		return
	}
	sf.write([]byte(fmt.Sprintf("[argos] engine %s %s at %s\n", w.model, why, time.Now().UTC().Format(time.RFC3339))))
	closeFile(path, sf)
	delete(w.tees, path)
	delete(w.teeRun, path)
}

// Path is the model/ file, if one is open.
func (w *Writer) Path() string {
	if w == nil {
		return ""
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.primaryPath
}

func (w *Writer) Write(p []byte) (int, error) {
	if w == nil {
		return len(p), nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return len(p), nil
	}
	runs := w.matching()
	live := map[string]bool{}
	for _, m := range runs {
		live[m.Path] = true
		if w.tees[m.Path] == nil {
			w.attach(m, "attached (already running)")
		}
	}
	for path := range w.tees {
		if !live[path] {
			w.detach(path, "detached (run ended)")
		}
	}
	if w.primary == nil && len(runs) == 0 {
		note := ""
		if w.firstRun != "" {
			note = "earlier output of this process is in " + w.firstRun
		}
		w.openPrimary(note)
	}
	if w.primary != nil {
		if w.primary.size.Load()+int64(len(p)) > MaxFileBytes {
			w.trimPrimary()
		}
		if w.primary != nil {
			w.primary.write(p)
		}
	}
	if len(w.tees) > 0 {
		w.pending = append(w.pending, p...)
		if i := bytes.LastIndexByte(w.pending, '\n'); i >= 0 {
			w.teeLines(w.pending[:i+1])
			w.pending = append(w.pending[:0], w.pending[i+1:]...)
		}
		if len(w.pending) > 64<<10 { // a line that never ends: hand it on as it is
			w.teeLines(append(w.pending, '\n'))
			w.pending = w.pending[:0]
		}
	} else {
		w.pending = w.pending[:0]
	}
	return len(p), nil
}

// trimPrimary drops the older half of the output, keeping the header: the
// trimmed copy is written beside the file, synced, then renamed over it, so a
// reset in the middle leaves one whole file or the other.
func (w *Writer) trimPrimary() {
	path := w.primaryPath
	src, err := os.Open(path)
	if err != nil {
		return
	}
	defer src.Close()
	size := w.primary.size.Load()
	keep := MaxFileBytes / 2
	if size-w.headerLen <= keep {
		return
	}
	tmp := path + ".trim"
	dst, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	ok := func() bool {
		if _, err := io.CopyN(dst, src, w.headerLen); err != nil {
			return false
		}
		if _, err := src.Seek(size-keep, io.SeekStart); err != nil {
			return false
		}
		r := bufio.NewReader(src)
		skipped, _ := r.ReadBytes('\n') // start on a whole line
		cut := size - keep + int64(len(skipped)) - w.headerLen
		fmt.Fprintf(dst, "[argos] %d MiB of older output cut here at %s to keep the log under %d MiB\n",
			cut>>20, time.Now().UTC().Format(time.RFC3339), MaxFileBytes>>20)
		if _, err := io.Copy(dst, r); err != nil {
			return false
		}
		return dst.Sync() == nil
	}()
	dst.Close()
	if !ok {
		_ = os.Remove(tmp)
		return
	}
	// Windows does not replace a file that is open, so both handles go first.
	// If the rename fails, the old file is opened again and goes on as it was.
	src.Close()
	closeFile(path, w.primary)
	if os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
	if sf, err := openAppend(path); err == nil {
		w.primary = sf
	} else {
		w.primary = nil
	}
}

// teeLines writes whole lines to every run file, each prefixed with the
// model, in one write per file so lines never mix with the builder's.
func (w *Writer) teeLines(chunk []byte) {
	prefix := []byte("[" + w.model + "] ")
	var b bytes.Buffer
	for _, ln := range bytes.SplitAfter(chunk, []byte("\n")) {
		if len(ln) == 0 {
			continue
		}
		b.Write(prefix)
		b.Write(ln)
	}
	for _, sf := range w.tees {
		if sf.size.Load()+int64(b.Len()) <= MaxFileBytes {
			sf.write(b.Bytes())
		}
	}
}

// Close writes the end of the log: when and how the process ended.
// stoppedByArgos says Argos asked it to stop (an unload, a swap, a shutdown).
func (w *Writer) Close(waitErr error, stoppedByArgos bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.closed = true
	if len(w.pending) > 0 && len(w.tees) > 0 {
		w.teeLines(append(w.pending, '\n'))
	}
	end := time.Now()
	exit := DescribeExit(waitErr)
	for path := range w.tees {
		w.detach(path, "exited ("+exit+")")
	}
	if w.primary != nil {
		by := "no"
		if stoppedByArgos {
			by = "yes"
		}
		w.primary.write([]byte(fmt.Sprintf("\n#argos ---\n#argos ended: %s\n#argos ended_unix: %s\n#argos exit: %s\n#argos stopped_by_argos: %s\n",
			end.UTC().Format(time.RFC3339Nano), strconv.FormatFloat(float64(end.UnixNano())/1e9, 'f', 3, 64), exit, by)))
		closeFile(w.primaryPath, w.primary)
		w.primary = nil
		Prune(filepath.Dir(w.primaryPath), Keep()) // what this file kept beyond the limit while open
	}
}

// DescribeExit is "exit status 0", "exit status 1", "signal: killed", ...
func DescribeExit(err error) string {
	if err == nil {
		return "exit status 0"
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.Error()
	}
	return "error: " + err.Error()
}

// ----- names, retention -----------------------------------------------------

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// FileName is "<UTC time>_<model>_<random>.log": names sort oldest first.
func FileName(t time.Time, model string) string {
	m := strings.Trim(unsafeName.ReplaceAllString(model, "-"), "-.")
	if len(m) > 80 {
		m = m[:80]
	}
	if m == "" {
		m = "engine"
	}
	return fmt.Sprintf("%s_%s_%04x.log", t.UTC().Format("20060102-150405.000"), m, time.Now().UnixNano()&0xffff)
}

// Prune keeps the newest keep .log files in dir (by name, which starts with
// the start time) and every file this process still writes.
func Prune(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".log") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	kept := 0
	for _, n := range names {
		p := filepath.Join(dir, n)
		if IsOpen(p) {
			continue // still written: kept, and not counted
		}
		if kept < keep {
			kept++
			continue
		}
		_ = os.Remove(p)
	}
}

// ----- header values --------------------------------------------------------

var secretName = regexp.MustCompile(`(?i)(key|token|passw|secret|auth|cred|private|cookie|session)`)
var secretValue = regexp.MustCompile(`(?i)^(sk-|hf_|ghp_|gho_|xox[bap]-|eyJ)|-----BEGIN`)
var urlPassword = regexp.MustCompile(`(://[^/\s:@]+):[^/\s@]+@`)

func redactValue(name, v string) string {
	if secretName.MatchString(name) || secretValue.MatchString(v) {
		return "[redacted]"
	}
	return urlPassword.ReplaceAllString(v, "$1:[redacted]@")
}

// RedactEnv is the env as "K=V K=V", any value that looks secret replaced.
func RedactEnv(env []string) string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		out = append(out, k+"="+quote(redactValue(k, v)))
	}
	return strings.Join(out, " ")
}

// RedactArgs is the command line, the value of any secret-looking flag (and
// any secret-looking value) replaced.
func RedactArgs(args []string) string {
	out := make([]string, 0, len(args))
	hideNext := false
	for _, a := range args {
		switch {
		case hideNext:
			a = "[redacted]"
			hideNext = false
		case strings.HasPrefix(a, "-"):
			name, v, hasV := strings.Cut(a, "=")
			if secretName.MatchString(name) {
				if hasV {
					a = name + "=[redacted]"
				} else {
					hideNext = true
				}
			} else if hasV {
				a = name + "=" + redactValue("", v)
			}
		default:
			if k, v, ok := strings.Cut(a, "="); ok && !strings.ContainsAny(k, " /") {
				a = k + "=" + redactValue(k, v) // an env assignment inside the command
			} else {
				a = redactValue("", a)
			}
		}
		out = append(out, quote(a))
	}
	return strings.Join(out, " ")
}

var gpuFlags = map[string]bool{"--device": true, "-dev": true, "--tensor-split": true, "-ts": true,
	"--main-gpu": true, "-mg": true, "--split-mode": true, "-sm": true, "-ngl": true, "--n-gpu-layers": true, "--gpu-layers": true}

// GPUs is which cards the process was given: the *_VISIBLE_DEVICES variables
// and the llama.cpp flags that place it.
func GPUs(args, env []string) string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasSuffix(k, "_VISIBLE_DEVICES") {
			out = append(out, kv)
		}
	}
	for i := 0; i < len(args); i++ {
		name, v, hasV := strings.Cut(args[i], "=")
		if !gpuFlags[name] {
			continue
		}
		if !hasV && i+1 < len(args) {
			v = args[i+1]
			i++
		}
		out = append(out, name+"="+v)
	}
	if len(out) == 0 {
		return "not pinned (every card the engine sees)"
	}
	return strings.Join(out, " ")
}

var bootID string
var bootOnce sync.Once

// BootID is the host's boot id: a log whose boot id is not the current one was
// cut off by a reboot or a reset.
func BootID() string {
	bootOnce.Do(func() {
		b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if err == nil {
			bootID = strings.TrimSpace(string(b))
		}
	})
	return bootID
}

func oneLine(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

func quote(s string) string {
	if s == "" {
		return "''"
	}
	if strings.ContainsAny(s, " \t'\"\\$`") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}
