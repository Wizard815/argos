package nodes

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Copying model files to a node. When the pool places a model on a node that
// does not have all its files, and copying is switched on, Argos sends them
// there before it starts llama-server: from this machine's models folder, or
// relayed from another node that has them.

// CopySpare is the disk space a copy leaves free on the node.
const CopySpare = 2 << 30

// SetCopy switches copying on or off. Saved with the picks.
func (r *Registry) SetCopy(on bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.copyOn = on
	return r.saveLocked()
}

// CopyOn reports whether Argos may copy model files to a node.
func (r *Registry) CopyOn() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.copyOn
}

var shardName = regexp.MustCompile(`(?i)^(.*)-(\d{5})-of-(\d{5})\.gguf$`)

// fileFlagSet are the llama-server flags that name a file it loads.
var fileFlagSet = map[string]bool{"--model": true, "--mmproj": true, "--model-draft": true, "--lora": true,
	"--lora-scaled": true, "--control-vector": true}

// ModelFiles is every .gguf file a llama-server command loads (model,
// projector, draft, LoRAs), the model first, with all shards of a split one.
func ModelFiles(argv []string) []string {
	var out []string
	add := func(p string, first bool) {
		if !strings.HasSuffix(strings.ToLower(p), ".gguf") {
			return
		}
		list := []string{p}
		if m := shardName.FindStringSubmatch(filepath.Base(p)); m != nil {
			n, _ := strconv.Atoi(m[3])
			dir := p[:len(p)-len(filepath.Base(p))] // as written, whatever the separator
			for i := 1; i <= min(n, 999); i++ {
				s := dir + fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[3])
				if s != p {
					list = append(list, s)
				}
			}
		}
		for i, f := range list {
			if slices.Contains(out, f) {
				continue
			}
			if first && i == 0 {
				out = slices.Insert(out, 0, f)
			} else {
				out = append(out, f)
			}
		}
	}
	for i := 0; i < len(argv); i++ {
		name, val, joined := strings.Cut(argv[i], "=")
		if full, ok := flagAliases[name]; ok {
			name = full
		}
		if !fileFlagSet[name] {
			continue
		}
		if !joined {
			if i+1 >= len(argv) {
				break
			}
			i++
			val = argv[i]
		}
		switch name {
		case "--lora":
			for _, f := range strings.Split(val, ",") {
				add(strings.TrimSpace(f), false)
			}
		case "--lora-scaled":
			for _, f := range strings.Split(val, ",") {
				if j := strings.LastIndex(f, ":"); j > 0 {
					f = f[:j]
				}
				add(strings.TrimSpace(f), false)
			}
		default:
			add(val, name == "--model")
		}
	}
	return out
}

// CopyName is where a copy of the file at path goes, relative to a models
// folder: what follows its "models" folder, else its folder and name, so that
// it is found again before a file of the same name elsewhere.
func CopyName(path string) string {
	parts := strings.Split(strings.Trim(filepath.ToSlash(filepath.Clean(path)), "/"), "/")
	for i := len(parts) - 2; i >= 0; i-- {
		if strings.EqualFold(parts[i], "models") {
			return strings.Join(parts[i+1:], "/")
		}
	}
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	return strings.Join(parts, "/")
}

// CopyItem is one file a node lacks.
type CopyItem struct {
	Path  string // as the command names it
	Dest  string // relative to the node's models folder
	Bytes int64
	From  string // the node it is read from; "" = this machine
	src   string // the path there
}

// has reports whether the node already has the file at path, of size bytes
// (0: size unknown). A file that only shares the name, not the folder, and
// has another size is a different file (every projector is "mmproj-F16").
func has(files []File, path string, bytes int64) bool {
	f, ok := FindFile(files, path)
	if !ok {
		return false
	}
	return bytes == 0 || f.Bytes == bytes || sharedTail(f.Path, path) > 1
}

// source finds the file at path on this machine, else on another online node.
func (r *Registry) source(target, path string) (CopyItem, bool) {
	it := CopyItem{Path: path, Dest: CopyName(path), src: path}
	if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
		it.Bytes = fi.Size()
		return it, true
	}
	for _, n := range r.Online() {
		if n.Name == target || !n.Copy {
			continue // an older node, or one set not to copy, cannot send files
		}
		if f, ok := FindFile(n.Files, path); ok {
			it.From, it.src, it.Bytes = n.Name, f.Path, f.Bytes
			return it, true
		}
	}
	return it, false
}

// CopyPlan is what has to be copied to node before it can run argv. ok is
// false when it cannot run there even so: copying is off, the node takes no
// files, its disk is too full, or nothing has the model itself. An empty plan
// with ok means it has everything already.
func (r *Registry) CopyPlan(node string, argv []string) (items []CopyItem, ok bool) {
	n, found := r.Get(node)
	files := ModelFiles(argv)
	if !found || !n.usable() || len(files) == 0 {
		return nil, false
	}
	var total int64
	for i, path := range files {
		it, src := r.source(node, path)
		if has(n.Files, path, it.Bytes) {
			continue
		}
		if !src {
			if i == 0 {
				return nil, false
			}
			continue // llama-server says what it is missing
		}
		items = append(items, it)
		total += it.Bytes
	}
	if len(items) == 0 {
		_, here := FindFile(n.Files, files[0])
		return nil, here
	}
	if !r.CopyOn() || !n.Copy {
		return nil, false
	}
	if n.System == nil || n.System.DiskFreeGiB*(1<<30) < float64(total+CopySpare) {
		return nil, false
	}
	return items, true
}

// addFile records a file a node has just received, ahead of its next report.
func (r *Registry) addFile(node string, f File) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n, ok := r.nodes[node]; ok {
		if _, dup := FindFile(n.Files, f.Path); !dup || !slices.Contains(n.Files, f) {
			n.Files = append(slices.Clone(n.Files), f)
		}
		if n.System != nil {
			sys := *n.System
			sys.DiskFreeGiB -= float64(f.Bytes) / (1 << 30)
			n.System = &sys
		}
	}
}

func (r *Registry) copyLock(key string) *sync.Mutex {
	r.copyMu.Lock()
	defer r.copyMu.Unlock()
	if r.copyLocks == nil {
		r.copyLocks = map[string]*sync.Mutex{}
	}
	if r.copyLocks[key] == nil {
		r.copyLocks[key] = &sync.Mutex{}
	}
	return r.copyLocks[key]
}

func fileURL(n Node, path string, transfer bool) string {
	base := n.URL
	if transfer && n.CopyURL != "" {
		base = strings.TrimRight(n.CopyURL, "/")
	}
	return base + "/node/file?path=" + url.QueryEscape(path)
}

type countingReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

// CopyEvery is how often a running copy reports how far it is.
var CopyEvery = 5 * time.Second

// Copy sends each item to node, one after another, and reports progress.
// Cancelling ctx stops it; the node removes what it had of the file.
func (r *Registry) Copy(ctx context.Context, node string, items []CopyItem, say func(string)) error {
	for _, it := range items {
		if err := r.copyOne(ctx, node, it, say); err != nil {
			return fmt.Errorf("copying %s to node %s: %w", filepath.Base(it.Path), node, err)
		}
	}
	return nil
}

func (r *Registry) copyOne(ctx context.Context, node string, it CopyItem, say func(string)) error {
	lock := r.copyLock(node + "\x00" + it.Dest)
	lock.Lock() // another model is sending the same file: wait for it
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	to, ok := r.Get(node)
	if !ok || !to.usable() {
		return fmt.Errorf("the node is not connected")
	}
	if has(to.Files, it.Path, it.Bytes) {
		return nil
	}

	var src io.ReadCloser
	from := "this machine"
	if it.From == "" {
		f, err := os.Open(it.src)
		if err != nil {
			return err
		}
		src = f
	} else {
		from = it.From
		n, ok := r.Get(it.From)
		if !ok || !n.usable() {
			return fmt.Errorf("node %s, which has the file, is not connected", it.From)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fileURL(n, it.src, true), nil)
		if err != nil {
			return err
		}
		req.Header.Set("X-Argos-Node-Token", r.Token())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return fmt.Errorf("node %s would not send it: %s", it.From, resp.Status)
		}
		src = resp.Body
	}
	defer src.Close()

	gib := float64(it.Bytes) / (1 << 30)
	name := filepath.Base(it.Path)
	say(fmt.Sprintf("copying %s (%.1f GiB) from %s to node %s", name, gib, from, node))
	body := &countingReader{r: src}
	start := time.Now()
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(CopyEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				say(fmt.Sprintf("copying %s: %d%%", name, body.n.Load()*100/max(it.Bytes, 1)))
			}
		}
	}()
	defer func() { close(done); wg.Wait() }()

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, fileURL(to, it.Dest, true), io.NopCloser(body))
	if err != nil {
		return err
	}
	req.ContentLength = it.Bytes
	req.Header.Set("X-Argos-Node-Token", r.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return fmt.Errorf("the node refused it: %s", strings.TrimSpace(string(msg)))
	}
	r.addFile(node, File{Path: it.Dest, Bytes: it.Bytes})
	took := time.Since(start)
	say(fmt.Sprintf("copied %s in %s (%.0f MB/s)", name, took.Round(time.Second), float64(it.Bytes)/1e6/max(took.Seconds(), 0.001)))
	return nil
}
