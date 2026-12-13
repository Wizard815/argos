// Package blender runs the generator script in a headless Blender.
package blender

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed generate.py
var Script []byte

// Variant is one model to make.
type Variant struct {
	ID     string             `json:"id"`
	Params map[string]float64 `json:"params"`
}

// Job is one Blender run over many variants of one drawing.
type Job struct {
	Drawing  string    `json:"drawing"`
	Out      string    `json:"out"` // each variant writes Out/<id>/
	Size     int       `json:"-"`
	Engine   string    `json:"-"`
	Exports  []string  `json:"exports"`
	Variants []Variant `json:"variants"`
}

// Runner makes models. The real one runs Blender; tests use a fake.
type Runner interface {
	Run(ctx context.Context, job Job, progress func(done, total int)) error
}

// Exec runs a Blender binary.
type Exec struct {
	Binary  string        // blender executable
	Find    func() string // when Binary is empty: where Blender is now ("" = not installed)
	WorkDir string        // where the script and job files go
	Timeout time.Duration // per job
}

// Run writes the job file and the script, starts Blender and reports
// progress from its "DTA-PROGRESS n/m" lines.
func (e *Exec) Run(ctx context.Context, job Job, progress func(done, total int)) error {
	bin := e.Binary
	if bin == "" && e.Find != nil {
		bin = e.Find()
	}
	if bin == "" {
		return errors.New("Blender isn't installed: install it under Engines -> Others -> Blender")
	}
	if e.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.Timeout)
		defer cancel()
	}
	if err := os.MkdirAll(e.WorkDir, 0o755); err != nil {
		return err
	}
	script := filepath.Join(e.WorkDir, "generate.py")
	if err := os.WriteFile(script, Script, 0o644); err != nil {
		return err
	}
	f, err := os.CreateTemp(e.WorkDir, "job-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	payload := map[string]any{
		"drawing":  job.Drawing,
		"out":      job.Out,
		"render":   map[string]any{"size": orInt(job.Size, 320), "engine": orStr(job.Engine, "WORKBENCH")},
		"exports":  job.Exports,
		"variants": job.Variants,
	}
	if err := json.NewEncoder(f).Encode(payload); err != nil {
		f.Close()
		return err
	}
	f.Close()

	cmd := exec.CommandContext(ctx, bin, "-b", "--factory-startup", "-noaudio",
		"--python-exit-code", "1", "-P", script, "--", f.Name())
	cmd.Dir = e.WorkDir
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var tail ring
	cmd.Stderr = &tail
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start blender (%s): %w", bin, err)
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		tail.Write([]byte(line + "\n"))
		if done, total, ok := parseProgress(line); ok && progress != nil {
			progress(done, total)
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return fmt.Errorf("blender stopped: %w", ctx.Err())
	}
	if err != nil {
		return fmt.Errorf("blender failed: %w: %s", err, tail.String())
	}
	return nil
}

func parseProgress(line string) (int, int, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(line), "DTA-PROGRESS ")
	if !ok {
		return 0, 0, false
	}
	a, b, ok := strings.Cut(rest, "/")
	if !ok {
		return 0, 0, false
	}
	done, err1 := strconv.Atoi(a)
	total, err2 := strconv.Atoi(b)
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return done, total, true
}

// ReadInfo reads a variant's info.json.
func ReadInfo(dir string, v any) error {
	b, err := os.ReadFile(filepath.Join(dir, "info.json"))
	if errors.Is(err, os.ErrNotExist) {
		return errors.New("blender wrote no result for this variant")
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// ring keeps the last few KB of output for error messages.
type ring struct {
	mu sync.Mutex
	b  []byte
}

func (r *ring) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.b = append(r.b, p...)
	if len(r.b) > 4096 {
		r.b = r.b[len(r.b)-4096:]
	}
	return len(p), nil
}

func (r *ring) String() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(r.b)), "\n")
	if len(lines) > 12 {
		lines = lines[len(lines)-12:]
	}
	return strings.Join(lines, "\n")
}

func orInt(v, d int) int {
	if v > 0 {
		return v
	}
	return d
}

func orStr(v, d string) string {
	if v != "" {
		return v
	}
	return d
}
