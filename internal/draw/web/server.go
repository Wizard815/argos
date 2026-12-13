// Package web serves the rating page and its API.
package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/draw/blender"
	"github.com/Wizard815/Argos/internal/draw/space"
	"github.com/Wizard815/Argos/internal/draw/store"
	"github.com/Wizard815/Argos/internal/draw/taste"
	"github.com/Wizard815/Argos/internal/draw/tweak"
)

// Config is the panel's settings.
type Config struct {
	RenderSize int
	Engine     string
	MaxBatch   int
	// Blender says where Blender is ("" when it isn't installed): asked on
	// every request, so installing it from Engines -> Others needs no restart.
	Blender func() string
	// Keep copies one finished model into the Images gallery, marked as made
	// by Blender. Argos fills it in; nil leaves the Keep button off.
	Keep func(ctx context.Context, k KeepRequest) (string, error)
}

// KeepRequest is one model to copy into the Images gallery. As is "mesh"
// (model.glb with front.png as its preview) or "picture" (front.png alone,
// e.g. to carry on in 3D figure).
type KeepRequest struct {
	As      string
	Title   string
	Ref     string // project/variant
	Dir     string // the variant's folder: model.glb, front.png, info.json
	Rigged  bool
	Params  map[string]float64
	Drawing string // the project's drawing file
}

// Server is the app.
type Server struct {
	cfg    Config
	store  *store.Store
	runner blender.Runner
	tweak  *tweak.Client
	log    *slog.Logger

	queue  chan job
	runMu  sync.Mutex // one Blender at a time
	rngMu  sync.Mutex
	rng    *rand.Rand
	stopWG sync.WaitGroup
}

type job struct {
	project string
	batch   int
}

// New builds a server. Call Start to run the worker.
func New(cfg Config, st *store.Store, runner blender.Runner, tw *tweak.Client, log *slog.Logger) *Server {
	if cfg.MaxBatch <= 0 {
		cfg.MaxBatch = 100
	}
	if log == nil {
		log = slog.Default()
	}
	return &Server{cfg: cfg, store: st, runner: runner, tweak: tw, log: log,
		queue: make(chan job, 256), rng: rand.New(rand.NewSource(time.Now().UnixNano()))}
}

// Start marks batches cut short by a restart as failed and runs the worker
// until ctx ends.
func (s *Server) Start(ctx context.Context) {
	s.recover()
	s.stopWG.Add(1)
	go func() {
		defer s.stopWG.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case j := <-s.queue:
				s.runBatch(ctx, j)
			}
		}
	}()
}

// Wait blocks until the worker has stopped.
func (s *Server) Wait() { s.stopWG.Wait() }

func (s *Server) recover() {
	ps, err := s.store.List()
	if err != nil {
		return
	}
	for _, p := range ps {
		stale := false
		for _, b := range p.Batches {
			if b.Status == "queued" || b.Status == "running" {
				stale = true
			}
		}
		if !stale {
			continue
		}
		s.store.Update(p.ID, func(p *store.Project) error {
			for i := range p.Batches {
				b := &p.Batches[i]
				if b.Status == "queued" || b.Status == "running" {
					b.Status, b.Error = "failed", "stopped when the app restarted; make a new batch"
				}
			}
			for i := range p.Variants {
				if p.Variants[i].Status == "pending" {
					p.Variants[i].Status, p.Variants[i].Error = "failed", "app restarted"
				}
			}
			return nil
		})
	}
}

// Handler returns the routes, relative to where Argos mounts them
// (/api/draw). Argos's own login and keys guard them.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /me", s.handleMe)
	mux.HandleFunc("GET /space", s.handleSpace)
	mux.HandleFunc("GET /projects", s.handleList)
	mux.HandleFunc("POST /projects", s.handleCreate)
	mux.HandleFunc("GET /projects/{id}", s.handleGet)
	mux.HandleFunc("PATCH /projects/{id}", s.handlePatch)
	mux.HandleFunc("DELETE /projects/{id}", s.handleDelete)
	mux.HandleFunc("PUT /projects/{id}/locks", s.handleLocks)
	mux.HandleFunc("POST /projects/{id}/batches", s.handleBatch)
	mux.HandleFunc("POST /projects/{id}/variants/{vid}/stars", s.handleStars)
	mux.HandleFunc("POST /projects/{id}/variants/{vid}/blend", s.handleBlend)
	mux.HandleFunc("POST /projects/{id}/variants/delete", s.handleDeleteVariants)
	mux.HandleFunc("POST /projects/{id}/variants/{vid}/keep", s.handleKeep)
	mux.HandleFunc("GET /projects/{id}/taste", s.handleTaste)
	mux.HandleFunc("GET /files/{id}/drawing", s.handleDrawing)
	mux.HandleFunc("GET /files/{id}/{vid}/{name}", s.handleFile)
	return secure(mux)
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) blender() string {
	if s.cfg.Blender == nil {
		return "blender"
	}
	return s.cfg.Blender()
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	b := s.blender()
	writeJSON(w, map[string]any{"tweak": s.tweak.Enabled(), "keep": s.cfg.Keep != nil,
		"blender": b != "", "blender_path": b, "max_batch": s.cfg.MaxBatch})
}

func (s *Server) handleSpace(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, space.Params)
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	ps, err := s.store.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type row struct {
		ID       string    `json:"id"`
		Name     string    `json:"name"`
		Created  time.Time `json:"created"`
		Variants int       `json:"variants"`
		Rated    int       `json:"rated"`
		Best     string    `json:"best,omitempty"`
	}
	out := []row{}
	for _, p := range ps {
		rw := row{ID: p.ID, Name: p.Name, Created: p.Created}
		best := 0
		for _, v := range p.Variants {
			if v.Status == "deleted" {
				continue
			}
			rw.Variants++
			if v.Stars > 0 {
				rw.Rated++
			}
			if v.Status == "ok" && v.Stars > best {
				best, rw.Best = v.Stars, v.ID
			}
		}
		out = append(out, rw)
	}
	writeJSON(w, out)
}

const maxUpload = 20 << 20

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload+1<<20)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		writeErr(w, http.StatusBadRequest, "the drawing is too big or the upload broke (20 MB max)")
		return
	}
	f, _, err := r.FormFile("drawing")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "pick a drawing (PNG, JPEG or WebP)")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxUpload+1))
	if err != nil || len(data) > maxUpload {
		writeErr(w, http.StatusBadRequest, "the drawing is too big (20 MB max)")
		return
	}
	ext := ""
	switch http.DetectContentType(data) {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/webp":
		ext = ".webp"
	default:
		writeErr(w, http.StatusBadRequest, "that file isn't a PNG, JPEG or WebP image")
		return
	}
	p, err := s.store.Create(r.FormValue("name"), ext, data)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, p)
}

func (s *Server) project(w http.ResponseWriter, r *http.Request) *store.Project {
	p, err := s.store.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "no such drawing")
		return nil
	}
	return p
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	if p := s.project(w, r); p != nil {
		writeJSON(w, p)
	}
}

func (s *Server) handlePatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name   *string `json:"name"`
		Shared *bool   `json:"shared"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	p, err := s.store.Update(r.PathValue("id"), func(p *store.Project) error {
		if in.Name != nil && len(*in.Name) > 0 && len(*in.Name) <= 80 {
			p.Name = *in.Name
		}
		if in.Shared != nil {
			p.Shared = *in.Shared
		}
		return nil
	})
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, p)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	for _, b := range p.Batches {
		if b.Status == "queued" || b.Status == "running" {
			writeErr(w, http.StatusConflict, "wait for the running batch to finish first")
			return
		}
	}
	if err := s.store.Delete(p.ID); err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleLocks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Locks map[string]float64 `json:"locks"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16384)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	clean := map[string]float64{}
	for k, v := range in.Locks {
		i := space.Index(k)
		if i < 0 {
			writeErr(w, http.StatusBadRequest, "unknown setting "+k)
			return
		}
		clean[k] = space.Params[i].Clamp(v)
	}
	p, err := s.store.Update(r.PathValue("id"), func(p *store.Project) error {
		p.Locks = clean
		return nil
	})
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, p)
}

func (s *Server) handleStars(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Stars int `json:"stars"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&in); err != nil || in.Stars < 0 || in.Stars > 5 {
		writeErr(w, http.StatusBadRequest, "stars must be 0 to 5 (0 clears)")
		return
	}
	vid := r.PathValue("vid")
	var out store.Variant
	_, err := s.store.Update(r.PathValue("id"), func(p *store.Project) error {
		v := p.Variant(vid)
		if v == nil {
			return store.ErrNotFound
		}
		if v.Status != "ok" {
			return errors.New("only finished models can be rated")
		}
		v.Stars = in.Stars
		v.Rated = time.Now().UTC()
		out = *v
		return nil
	})
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	writeJSON(w, out)
}

var errBusy = errors.New("a batch is already being made for this drawing")

// handleDeleteVariants removes models and their files. Their settings and
// stars stay in project.json (status "deleted"), so the taste model keeps
// learning from them and never makes the same one again.
func (s *Server) handleDeleteVariants(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil || len(in.IDs) == 0 || len(in.IDs) > 1000 {
		writeErr(w, http.StatusBadRequest, "send {\"ids\": [...]} with 1 to 1000 model ids")
		return
	}
	want := map[string]bool{}
	for _, id := range in.IDs {
		if !store.ValidID(id) {
			writeErr(w, http.StatusBadRequest, "bad model id")
			return
		}
		want[id] = true
	}
	var gone []string
	p, err := s.store.Update(r.PathValue("id"), func(p *store.Project) error {
		gone = gone[:0]
		for i := range p.Variants {
			v := &p.Variants[i]
			if !want[v.ID] {
				continue
			}
			if v.Status == "pending" {
				return errors.New("a model in that list is still being made; wait for the batch to finish")
			}
			if v.Status != "deleted" {
				v.Status, v.Info, v.Error = "deleted", nil, ""
				gone = append(gone, v.ID)
			}
		}
		return nil
	})
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	for _, id := range gone {
		os.RemoveAll(s.store.VariantDir(p.ID, id))
	}
	writeJSON(w, map[string]any{"deleted": len(gone)})
}

// BatchRequest asks for a new batch.
type BatchRequest struct {
	Count   int     `json:"count"`
	Explore float64 `json:"explore"`
	Wild    int     `json:"wild"`
	Anchor  string  `json:"anchor"` // variant id to search around
	Tweak   string  `json:"tweak"`  // words for the tweak model
	// Params are settings picked by hand. The first model uses them as they
	// are; the rest of the batch are small changes around them.
	Params map[string]float64 `json:"params"`
}

func (s *Server) handleBatch(w http.ResponseWriter, r *http.Request) {
	var in BatchRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON")
		return
	}
	if in.Count < 1 || in.Count > s.cfg.MaxBatch {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("count must be 1 to %d", s.cfg.MaxBatch))
		return
	}
	if in.Wild < 0 || in.Wild > in.Count {
		in.Wild = 0
	}
	in.Explore = clamp01(in.Explore)
	p := s.project(w, r)
	if p == nil {
		return
	}
	for _, b := range p.Batches {
		if b.Status == "queued" || b.Status == "running" {
			writeErr(w, http.StatusConflict, "a batch is already being made for this drawing")
			return
		}
	}

	var anchors [][]float64
	note := ""
	var base map[string]float64
	if in.Anchor != "" {
		v := p.Variant(in.Anchor)
		if v == nil {
			writeErr(w, http.StatusNotFound, "no such variant")
			return
		}
		base = v.Params
		anchors = append(anchors, space.ToVec(v.Params))
		note = "more like " + v.ID
	}
	exact, exactSource := []float64(nil), ""
	if len(in.Params) > 0 {
		hand := map[string]float64{}
		for k, v := range bestParams(p) {
			hand[k] = v
		}
		if base != nil {
			for k, v := range base {
				hand[k] = v
			}
		}
		for k, v := range in.Params {
			i := space.Index(k)
			if i < 0 {
				writeErr(w, http.StatusBadRequest, "unknown setting "+k)
				return
			}
			hand[k] = space.Params[i].Clamp(v)
		}
		base = hand
		anchors = [][]float64{space.ToVec(hand)}
		exact, exactSource = anchors[0], "manual"
		note = "set by hand"
	}
	if in.Tweak != "" {
		if base == nil {
			base = bestParams(p)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		res, err := s.tweak.Ask(ctx, in.Tweak, base)
		cancel()
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		tweaked := map[string]float64{}
		for k, v := range base {
			tweaked[k] = v
		}
		for k, v := range res.Changes {
			tweaked[k] = v
		}
		anchors = [][]float64{space.ToVec(tweaked)}
		exact, exactSource = anchors[0], "tweak"
		note = "tweak: " + in.Tweak
		if res.Why != "" {
			note += " (" + res.Why + ")"
		}
	}

	samples, made := s.samples(p)
	model, err := taste.Fit(samples)
	if err != nil {
		s.log.Warn("taste fit failed, picking without it", "err", err)
		model = nil
	}
	s.rngMu.Lock()
	picks := taste.Suggest(model, samples, taste.Request{Count: in.Count, Explore: in.Explore,
		Wild: in.Wild, Anchors: anchors, Locks: p.Locks, Made: made}, s.rng)
	s.rngMu.Unlock()
	if exact != nil && len(picks) > 0 {
		// the first one is exactly what was asked for
		x := space.ApplyLocks(append([]float64(nil), exact...), p.Locks)
		picks[0] = taste.Pick{X: x, Source: exactSource}
	}

	var bn int
	updated, err := s.store.Update(p.ID, func(p *store.Project) error {
		for _, b := range p.Batches {
			if b.Status == "queued" || b.Status == "running" {
				return errBusy
			}
		}
		bn = len(p.Batches) + 1
		p.Batches = append(p.Batches, store.Batch{N: bn, Status: "queued", Total: len(picks),
			Note: note, Created: time.Now().UTC()})
		for _, pk := range picks {
			params := space.FromVec(pk.X)
			for k, v := range space.Fixed {
				params[k] = v
			}
			p.Variants = append(p.Variants, store.Variant{ID: store.NewID(), Batch: bn,
				Params: params, Source: pk.Source, Guess: pk.Guess, Status: "pending"})
		}
		return nil
	})
	if errors.Is(err, errBusy) {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeStoreErr(w, err)
		return
	}
	select {
	case s.queue <- job{project: p.ID, batch: bn}:
	default:
		s.failBatch(p.ID, bn, "too many batches waiting; try again in a minute")
		writeErr(w, http.StatusServiceUnavailable, "too many batches waiting; try again in a minute")
		return
	}
	writeJSON(w, updated)
}

// samples gathers rated variants: this drawing's, plus other drawings'
// when the project shares taste. made is every variant of this drawing.
func (s *Server) samples(p *store.Project) (out []taste.Sample, made [][]float64) {
	for _, v := range p.Variants {
		x := space.ToVec(v.Params)
		made = append(made, x)
		if v.Stars > 0 {
			out = append(out, taste.Sample{X: x, Stars: v.Stars, Own: true})
		}
	}
	if !p.Shared {
		return out, made
	}
	ps, err := s.store.List()
	if err != nil {
		return out, made
	}
	var other []store.Variant
	for _, q := range ps {
		if q.ID == p.ID {
			continue
		}
		for _, v := range q.Variants {
			if v.Stars > 0 {
				other = append(other, v)
			}
		}
	}
	sort.Slice(other, func(i, j int) bool { return other[i].Rated.Before(other[j].Rated) })
	for _, v := range other {
		out = append(out, taste.Sample{X: space.ToVec(v.Params), Stars: v.Stars})
	}
	return out, made
}

func bestParams(p *store.Project) map[string]float64 {
	best := 0
	params := space.Defaults()
	for _, v := range p.Variants {
		if v.Status == "ok" && v.Stars > best {
			best, params = v.Stars, v.Params
		}
	}
	return params
}

func (s *Server) failBatch(pid string, n int, msg string) {
	s.store.Update(pid, func(p *store.Project) error {
		if b := p.Batch(n); b != nil {
			b.Status, b.Error, b.Finished = "failed", msg, time.Now().UTC()
		}
		for i := range p.Variants {
			if p.Variants[i].Batch == n && p.Variants[i].Status == "pending" {
				p.Variants[i].Status, p.Variants[i].Error = "failed", msg
			}
		}
		return nil
	})
}

func (s *Server) runBatch(ctx context.Context, j job) {
	p, err := s.store.Get(j.project)
	if err != nil {
		return
	}
	var vars []blender.Variant
	for _, v := range p.Variants {
		if v.Batch == j.batch && v.Status == "pending" {
			vars = append(vars, blender.Variant{ID: v.ID, Params: v.Params})
		}
	}
	s.store.Update(j.project, func(p *store.Project) error {
		if b := p.Batch(j.batch); b != nil {
			b.Status = "running"
		}
		return nil
	})
	vdir := filepath.Join(s.store.ProjectDir(p.ID), "v")
	bj := blender.Job{Drawing: filepath.Join(s.store.ProjectDir(p.ID), p.Drawing), Out: vdir,
		Size: s.cfg.RenderSize, Engine: s.cfg.Engine, Exports: []string{"glb"}, Variants: vars}
	s.runMu.Lock()
	start := time.Now()
	runErr := s.runner.Run(ctx, bj, func(done, total int) {
		s.store.Update(j.project, func(p *store.Project) error {
			if b := p.Batch(j.batch); b != nil {
				b.Done = done
			}
			return nil
		})
	})
	s.runMu.Unlock()
	s.log.Info("batch finished", "project", p.ID, "batch", j.batch, "variants", len(vars),
		"seconds", time.Since(start).Seconds(), "err", runErr)

	s.store.Update(j.project, func(p *store.Project) error {
		okN := 0
		for i := range p.Variants {
			v := &p.Variants[i]
			if v.Batch != j.batch || v.Status != "pending" {
				continue
			}
			var info store.Info
			if err := blender.ReadInfo(s.store.VariantDir(p.ID, v.ID), &info); err != nil {
				v.Status, v.Error = "failed", err.Error()
				continue
			}
			v.Info = &info
			if info.OK {
				v.Status = "ok"
				okN++
			} else {
				v.Status, v.Error = "failed", info.Error
			}
		}
		b := p.Batch(j.batch)
		if b == nil {
			return nil
		}
		b.Finished = time.Now().UTC()
		b.Done = b.Total
		switch {
		case okN > 0:
			b.Status = "done"
		case runErr != nil:
			b.Status, b.Error = "failed", runErr.Error()
		default:
			b.Status, b.Error = "failed", "no variant came out; see each variant's error"
		}
		return nil
	})
}

// handleBlend makes a .blend for one variant on demand.
func (s *Server) handleBlend(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	v := p.Variant(r.PathValue("vid"))
	if v == nil || v.Status != "ok" {
		writeErr(w, http.StatusNotFound, "no finished variant with that id")
		return
	}
	dst := filepath.Join(s.store.VariantDir(p.ID, v.ID), "model.blend")
	if _, err := os.Stat(dst); err == nil {
		writeJSON(w, map[string]string{"url": fmt.Sprintf("/api/draw/files/%s/%s/model.blend", p.ID, v.ID)})
		return
	}
	tmp, err := os.MkdirTemp(s.store.ProjectDir(p.ID), ".blend-")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(tmp)
	bj := blender.Job{Drawing: filepath.Join(s.store.ProjectDir(p.ID), p.Drawing), Out: tmp,
		Size: 64, Engine: s.cfg.Engine, Exports: []string{"blend"},
		Variants: []blender.Variant{{ID: v.ID, Params: v.Params}}}
	s.runMu.Lock()
	err = s.runner.Run(r.Context(), bj, nil)
	s.runMu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Blender couldn't save the .blend: "+err.Error())
		return
	}
	if err := os.Rename(filepath.Join(tmp, v.ID, "model.blend"), dst); err != nil {
		writeErr(w, http.StatusInternalServerError, "Blender didn't write a .blend file")
		return
	}
	writeJSON(w, map[string]string{"url": fmt.Sprintf("/api/draw/files/%s/%s/model.blend", p.ID, v.ID)})
}

// handleKeep copies one finished model into the Images gallery (Argos marks
// it "blender": no AI made it). One way: nothing from the gallery comes back
// into this panel.
func (s *Server) handleKeep(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Keep == nil {
		writeErr(w, http.StatusConflict, "there is no gallery here")
		return
	}
	var in struct {
		As string `json:"as"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
	if in.As != "picture" {
		in.As = "mesh"
	}
	p := s.project(w, r)
	if p == nil {
		return
	}
	v := p.Variant(r.PathValue("vid"))
	if v == nil || v.Status != "ok" {
		writeErr(w, http.StatusNotFound, "no finished model with that id")
		return
	}
	id, err := s.cfg.Keep(r.Context(), KeepRequest{As: in.As, Title: fmt.Sprintf("%s #%s", p.Name, v.ID),
		Ref: p.ID + "/" + v.ID, Dir: s.store.VariantDir(p.ID, v.ID), Rigged: true, Params: v.Params,
		Drawing: filepath.Join(s.store.ProjectDir(p.ID), p.Drawing)})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, map[string]string{"id": id})
}

func (s *Server) handleTaste(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	samples, _ := s.samples(p)
	own := 0
	for _, x := range samples {
		if x.Own {
			own++
		}
	}
	model, _ := taste.Fit(samples)
	eff := taste.Influence(model, samples)
	if len(eff) > 8 {
		eff = eff[:8]
	}
	writeJSON(w, map[string]any{"own": own, "other": len(samples) - own, "effects": eff})
}

var fileTypes = map[string]string{
	"front.png":   "image/png",
	"back.png":    "image/png",
	"side.png":    "image/png",
	"model.glb":   "model/gltf-binary",
	"model.blend": "application/octet-stream",
	"info.json":   "application/json",
}

func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	id, vid, name := r.PathValue("id"), r.PathValue("vid"), r.PathValue("name")
	ct, ok := fileTypes[name]
	if !ok || !store.ValidID(id) || !store.ValidID(vid) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	if name == "model.glb" || name == "model.blend" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", vid+"-"+name))
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, filepath.Join(s.store.VariantDir(id, vid), name))
}

func (s *Server) handleDrawing(w http.ResponseWriter, r *http.Request) {
	p := s.project(w, r)
	if p == nil {
		return
	}
	http.ServeFile(w, r, filepath.Join(s.store.ProjectDir(p.ID), p.Drawing))
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func writeStoreErr(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	writeErr(w, http.StatusBadRequest, err.Error())
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
