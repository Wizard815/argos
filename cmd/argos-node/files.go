package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/Wizard815/Argos/internal/nodes"
)

// Model files Argos copies to this PC (PUT) or from it to another node (GET).
// Only .gguf files, only inside the models folders; a file that is already
// there is never overwritten.

// canReceive reports whether Argos may write into the first models folder.
func (a *agent) canReceive() bool {
	if a.s.noCopy || len(a.s.models) == 0 {
		return false
	}
	// asked every heartbeat, so nothing is written: that would keep a sleeping disk awake
	return syscall.Access(a.s.models[0], 2 /* W_OK */) == nil // false on a read-only mount
}

func freeBytes(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil
}

func (a *agent) handlePutFile(w http.ResponseWriter, r *http.Request) {
	rel := filepath.FromSlash(r.URL.Query().Get("path"))
	switch {
	case !a.canReceive():
		http.Error(w, "this node takes no files: mount its models folder read-write and leave ARGOS_NODE_COPY on", http.StatusForbidden)
		return
	case !filepath.IsLocal(rel) || !strings.HasSuffix(strings.ToLower(rel), ".gguf"):
		http.Error(w, "path must be a .gguf file inside the models folder", http.StatusBadRequest)
		return
	case r.ContentLength <= 0:
		http.Error(w, "no file size sent", http.StatusLengthRequired)
		return
	}
	dest := filepath.Join(a.s.models[0], rel)
	if fi, err := os.Stat(dest); err == nil {
		if fi.Size() == r.ContentLength {
			io.Copy(io.Discard, r.Body)
			a.rescan(true)
			return
		}
		http.Error(w, "a different file is already at "+dest+": it is not overwritten", http.StatusConflict)
		return
	}
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if free, err := freeBytes(dir); err == nil && free < r.ContentLength+nodes.CopySpare {
		http.Error(w, fmt.Sprintf("not enough disk space: %d GiB free", free>>30), http.StatusInsufficientStorage)
		return
	}
	tmp, err := os.CreateTemp(dir, ".copy-*.part")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.Remove(tmp.Name()) // gone already once renamed
	log("copy: receiving %s (%.1f GiB)", rel, float64(r.ContentLength)/(1<<30))
	n, err := io.Copy(tmp, r.Body)
	if err == nil && n != r.ContentLength {
		err = fmt.Errorf("got %d of %d bytes", n, r.ContentLength)
	}
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dest)
	}
	if err != nil {
		log("copy: %s failed: %v", rel, err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	a.rescan(true)
	log("copy: %s is here", rel)
}

// handleGetFile sends a model file from the node's own list.
func (a *agent) handleGetFile(w http.ResponseWriter, r *http.Request) {
	a.rescan(false)
	a.mu.Lock()
	p := a.paths[r.URL.Query().Get("path")]
	a.mu.Unlock()
	if p == "" || a.s.noCopy {
		http.Error(w, "no such model file to send", http.StatusNotFound)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, filepath.Base(p), fi.ModTime(), f)
}
