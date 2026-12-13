package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/draw/blender"
	"github.com/Wizard815/Argos/internal/draw/store"
	"github.com/Wizard815/Argos/internal/draw/tweak"
	"github.com/Wizard815/Argos/internal/draw/web"
	"github.com/Wizard815/Argos/internal/gallery"
)

// The Images page's "From a drawing" panel (internal/draw): Wizard's drawings
// into rigged 3D models with Blender, learning his taste from stars. No AI
// makes the shapes, colours or bones, so what it keeps in the gallery is
// marked made_by "blender" (Steam-safe). Blender is installed from Engines ->
// Others into the runners folder; the panel works without it and says so.

type drawPanel struct {
	once sync.Once
	srv  *web.Server
	err  error
}

// drawDir is where the panel keeps projects: ARGOS_DRAW_DIR, else draw/ next
// to ARGOS_DB.
func drawDir() string {
	if d := os.Getenv("ARGOS_DRAW_DIR"); d != "" {
		return d
	}
	if db := os.Getenv("ARGOS_DB"); db != "" {
		return filepath.Join(filepath.Dir(db), "draw")
	}
	return ""
}

// findBlender is where Blender is now, or "": ARGOS_BLENDER, the install
// from Engines -> Others (runners/blender next to ARGOS_DB), a copy built
// into the image, then PATH. Asked on every batch, so an install needs no
// restart.
func findBlender() string {
	if b := os.Getenv("ARGOS_BLENDER"); b != "" {
		return b
	}
	var tries []string
	if db := os.Getenv("ARGOS_DB"); db != "" {
		tries = append(tries, filepath.Join(filepath.Dir(db), "runners", "blender", "blender"))
	}
	if r := os.Getenv("ARGOS_RUNNERS_DIR"); r != "" {
		tries = append(tries, filepath.Join(r, "blender", "blender"))
	}
	tries = append(tries, "/opt/blender/blender")
	for _, t := range tries {
		if st, err := os.Stat(t); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return t
		}
	}
	if p, err := exec.LookPath("blender"); err == nil {
		return p
	}
	return ""
}

// blenderRemote is the argos-blender worker to send jobs to, or "" for the
// Blender installed here: Engines -> Others -> Blender -> "a service that
// is already running" writes its URL into runners/blender.json. The token is
// ARGOS_BLENDER_TOKEN, an env var on both containers.
func blenderRemote() string {
	if u := os.Getenv("ARGOS_BLENDER_URL"); u != "" {
		return u
	}
	db := os.Getenv("ARGOS_DB")
	if db == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(db), "runners", "blender.json"))
	if err != nil {
		return ""
	}
	var c struct {
		Where string `json:"where"`
		URL   string `json:"url"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Where != "url" {
		return ""
	}
	return strings.TrimSpace(c.URL)
}

// blenderWhere says where the panel's Blender is, for the page: a path, a
// worker URL, or "".
func blenderWhere() string {
	if u := blenderRemote(); u != "" {
		return u
	}
	return findBlender()
}

// drawRunner runs a job here or on the worker, decided per job so a change
// in Engines -> Others needs no restart.
type drawRunner struct{ local *blender.Exec }

func (d drawRunner) Run(ctx context.Context, job blender.Job, progress func(done, total int)) error {
	if u := blenderRemote(); u != "" {
		return (&blender.Remote{URL: u, Token: os.Getenv("ARGOS_BLENDER_TOKEN")}).Run(ctx, job, progress)
	}
	return d.local.Run(ctx, job, progress)
}

// drawTweakURL is the Argos builder's /v1, where the model name "assistant"
// is the Assistant's chat model (the tweak box turns words into settings).
func drawTweakURL() string {
	if u := os.Getenv("ARGOS_DRAW_TWEAK_URL"); u != "" {
		return u
	}
	return "http://127.0.0.1:8080/v1"
}

func (s *Server) drawServer() (*web.Server, error) {
	s.draw.once.Do(func() {
		dir := drawDir()
		if dir == "" {
			s.draw.err = errors.New("no folder for drawings: set ARGOS_DRAW_DIR (or ARGOS_DB)")
			return
		}
		st, err := store.Open(dir)
		if err != nil {
			s.draw.err = err
			return
		}
		runner := drawRunner{local: &blender.Exec{Find: findBlender, WorkDir: filepath.Join(dir, "work"), Timeout: 30 * time.Minute}}
		tw := &tweak.Client{BaseURL: drawTweakURL(), Model: tweak.FollowAssistant}
		srv := web.New(web.Config{RenderSize: 320, Engine: "WORKBENCH", MaxBatch: 100, Blender: blenderWhere,
			Keep: s.drawKeep}, st, runner, tw, nil)
		srv.Start(s.shutdownCtx)
		s.draw.srv = srv
	})
	return s.draw.srv, s.draw.err
}

func (s *Server) handleDraw(w http.ResponseWriter, r *http.Request) {
	srv, err := s.drawServer()
	if err != nil {
		imgError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	http.StripPrefix("/api/draw", srv.Handler()).ServeHTTP(w, r)
}

// drawKeep copies one panel model into the gallery as made_by "blender". The
// only route that sets "blender": nothing a caller sends can.
func (s *Server) drawKeep(_ context.Context, k web.KeepRequest) (string, error) {
	g := s.galleryStore()
	if g.Dir() == "" {
		return "", errors.New("no gallery folder: set imageGalleryDir in the config")
	}
	front, err := os.ReadFile(filepath.Join(k.Dir, "front.png"))
	if err != nil {
		return "", errors.New("this model has no front picture")
	}
	vars := map[string]any{}
	for name, v := range k.Params {
		vars[name] = v
	}
	e := &gallery.Entry{Model: "blender", Title: strings.TrimSpace(k.Title), Ref: k.Ref, From: "drawing",
		MadeBy: "blender", Vars: vars, Batch: gallery.NewID(time.Now())}
	if k.As == "picture" {
		e.Kind, e.Mime = "image", "image/png"
		if err := g.Save(e, front, nil); err != nil {
			return "", err
		}
		return e.ID, nil
	}
	glb, err := os.ReadFile(filepath.Join(k.Dir, "model.glb"))
	if err != nil {
		return "", errors.New("this model has no GLB file")
	}
	e.Kind, e.Mime, e.Rigged = "mesh", "model/gltf-binary", k.Rigged
	if err := g.Save(e, glb, front); err != nil {
		return "", err
	}
	return e.ID, nil
}
