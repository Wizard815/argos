package blender

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Remote sends jobs to an argos-blender worker (cmd/argos-blender): Blender
// in its own container instead of inside Argos. The drawing goes up with the
// job; the variant folders come back as a tar and are written into job.Out.
type Remote struct {
	URL    string // e.g. http://argos-blender:8161
	Token  string // ARGOS_BLENDER_TOKEN on both sides; empty = none
	Client *http.Client
}

// MaxResult caps what a worker may send back for one job.
const MaxResult = 2 << 30

func (r *Remote) Run(ctx context.Context, job Job, progress func(done, total int)) error {
	if r.URL == "" {
		return errors.New("no Blender worker address set")
	}
	spec, err := json.Marshal(wireJob{Size: job.Size, Engine: job.Engine, Exports: job.Exports, Variants: job.Variants})
	if err != nil {
		return err
	}
	drawing, err := os.ReadFile(job.Drawing)
	if err != nil {
		return err
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("job", string(spec))
	fw, _ := mw.CreateFormFile("drawing", "drawing"+filepath.Ext(job.Drawing))
	fw.Write(drawing)
	mw.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(r.URL, "/")+"/run", &body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	c := r.Client
	if c == nil {
		c = &http.Client{Timeout: 60 * time.Minute}
	}
	resp, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("the Blender worker at %s isn't answering: %w", r.URL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return fmt.Errorf("the Blender worker refused the job (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if err := Untar(io.LimitReader(resp.Body, MaxResult), job.Out, job.Variants); err != nil {
		return err
	}
	if progress != nil {
		progress(len(job.Variants), len(job.Variants))
	}
	return nil
}

// wireJob is a Job without paths: the worker picks its own.
type wireJob struct {
	Size     int       `json:"size"`
	Engine   string    `json:"engine"`
	Exports  []string  `json:"exports"`
	Variants []Variant `json:"variants"`
}

// Untar writes a worker's answer into out: only <variant id>/<plain file
// name> entries for the variants asked for, nothing else.
func Untar(r io.Reader, out string, vs []Variant) error {
	want := map[string]bool{}
	for _, v := range vs {
		want[v.ID] = true
	}
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("the Blender worker's answer is broken: %w", err)
		}
		if h.Typeflag != tar.TypeReg {
			continue
		}
		dir, name, ok := strings.Cut(h.Name, "/")
		if !ok || !want[dir] || name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			continue
		}
		if err := os.MkdirAll(filepath.Join(out, dir), 0o755); err != nil {
			return err
		}
		f, err := os.Create(filepath.Join(out, dir, name))
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		f.Close()
		if err != nil {
			return err
		}
	}
}

// Tar writes every variant folder under dir as <id>/<file>.
func Tar(w io.Writer, dir string, vs []Variant) error {
	tw := tar.NewWriter(w)
	for _, v := range vs {
		files, err := os.ReadDir(filepath.Join(dir, v.ID))
		if err != nil {
			continue // a variant that failed writes nothing
		}
		for _, f := range files {
			if !f.Type().IsRegular() {
				continue
			}
			data, err := os.ReadFile(filepath.Join(dir, v.ID, f.Name()))
			if err != nil {
				return err
			}
			if err := tw.WriteHeader(&tar.Header{Name: v.ID + "/" + f.Name(), Mode: 0o644, Size: int64(len(data))}); err != nil {
				return err
			}
			if _, err := tw.Write(data); err != nil {
				return err
			}
		}
	}
	return tw.Close()
}

// Worker serves /run and /health for argos-blender: it runs jobs with Exec,
// one at a time.
type Worker struct {
	Exec  *Exec
	Token string
	Dir   string // scratch folder for jobs
	mu    sync.Mutex
}

func (wk *Worker) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		bin := wk.Exec.Binary
		if bin == "" && wk.Exec.Find != nil {
			bin = wk.Exec.Find()
		}
		if bin == "" {
			http.Error(w, "Blender isn't installed in this container", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /run", wk.run)
	return mux
}

func (wk *Worker) run(w http.ResponseWriter, r *http.Request) {
	if wk.Token != "" && r.Header.Get("Authorization") != "Bearer "+wk.Token {
		http.Error(w, "wrong or missing token (ARGOS_BLENDER_TOKEN)", http.StatusUnauthorized)
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, "send a multipart form with job and drawing", http.StatusBadRequest)
		return
	}
	var spec wireJob
	if err := json.Unmarshal([]byte(r.FormValue("job")), &spec); err != nil || len(spec.Variants) == 0 || len(spec.Variants) > 200 {
		http.Error(w, "job must list 1 to 200 variants", http.StatusBadRequest)
		return
	}
	for _, v := range spec.Variants {
		if !validID(v.ID) {
			http.Error(w, "bad variant id", http.StatusBadRequest)
			return
		}
	}
	f, _, err := r.FormFile("drawing")
	if err != nil {
		http.Error(w, "no drawing", http.StatusBadRequest)
		return
	}
	defer f.Close()
	tmp, err := os.MkdirTemp(wk.Dir, "job-")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer os.RemoveAll(tmp)
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	ext := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp"}[http.DetectContentType(head[:n])]
	if ext == "" {
		http.Error(w, "the drawing must be a PNG, JPEG or WebP", http.StatusBadRequest)
		return
	}
	drawing := filepath.Join(tmp, "drawing"+ext)
	out, err := os.Create(drawing)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	out.Write(head[:n])
	io.Copy(out, io.LimitReader(f, 64<<20))
	out.Close()
	res := filepath.Join(tmp, "out")
	job := Job{Drawing: drawing, Out: res, Size: spec.Size, Engine: spec.Engine, Exports: spec.Exports, Variants: spec.Variants}
	wk.mu.Lock()
	err = wk.Exec.Run(r.Context(), job, nil)
	wk.mu.Unlock()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/x-tar")
	Tar(w, res, spec.Variants)
}

func validID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
