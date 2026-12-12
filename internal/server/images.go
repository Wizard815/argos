package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/comfy"
	"github.com/Wizard815/Argos/internal/gallery"
)

// The Images page: pick a ComfyUI workflow (a model served by argos-comfy),
// make up to 16 results, keep them in a gallery with stars.
//
//	GET    /api/images/workflows        -> workflows with their settings and choices
//	POST   /api/images/generate         {model, prompt, n, size, seed, vars, source | image}
//	GET    /api/images                  ?kind&model&min_stars&batch&limit&before
//	GET    /api/images/{id}/file        the PNG or GLB
//	GET    /api/images/{id}/preview     the picture a mesh was made from
//	POST   /api/images/{id}             {stars, note}
//	DELETE /api/images/{id}
//
// generate runs the request through Argos's own /v1 routes with the caller's
// headers, so keys, the activity log and model loading work as for any app.

// imageWorkflow is one workflow as the page sees it.
type imageWorkflow struct {
	ID          string              `json:"id"`
	ArgosModel  string              `json:"argos_model"`
	Kind        comfy.Kind          `json:"kind"`
	Description string              `json:"description,omitempty"`
	Defaults    map[string]any      `json:"defaults"`
	Vars        []string            `json:"vars"`
	Choices     map[string][]string `json:"choices,omitempty"`
	NeedsImage  bool                `json:"needs_image"`
	UsesPrompt  bool                `json:"uses_prompt"`
}

type comfyModel struct {
	model     string
	comfyURL  string
	templates map[string]*comfy.Template
	single    bool
	err       error
}

// cmdFlag reads --name VALUE or --name=VALUE from a model's cmd.
func cmdFlag(fields []string, name string) string {
	for i, f := range fields {
		if f == "--"+name && i+1 < len(fields) {
			return fields[i+1]
		}
		if v, ok := strings.CutPrefix(f, "--"+name+"="); ok {
			return v
		}
	}
	return ""
}

// comfyModels finds the models whose cmd runs argos-comfy and loads their
// templates from the same flags the bridge reads.
func (s *Server) comfyModels() []comfyModel {
	var out []comfyModel
	ids := make([]string, 0, len(s.cfg.Models))
	for id := range s.cfg.Models {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		mc := s.cfg.Models[id]
		if !strings.Contains(mc.Cmd, "argos-comfy") {
			continue
		}
		fields := strings.Fields(mc.Cmd)
		cm := comfyModel{model: id, comfyURL: cmdFlag(fields, "comfy")}
		if cm.comfyURL == "" {
			cm.comfyURL = os.Getenv("COMFYUI_URL")
		}
		if cm.comfyURL == "" {
			cm.comfyURL = "http://comfyui:8188"
		}
		if wf := cmdFlag(fields, "workflow"); wf != "" {
			t, err := comfy.LoadTemplate(wf)
			cm.err = err
			if err == nil {
				cm.templates = map[string]*comfy.Template{id: t}
				cm.single = true
			}
		} else if dir := cmdFlag(fields, "workflows"); dir != "" {
			cm.templates, cm.err = comfy.LoadDir(dir)
		} else {
			cm.err = fmt.Errorf("%s runs argos-comfy without --workflow or --workflows", id)
		}
		out = append(out, cm)
	}
	return out
}

type objectInfoCache struct {
	mu   sync.Mutex
	info map[string]comfy.ObjectInfo
	at   map[string]time.Time
}

var comfyInfo = &objectInfoCache{info: map[string]comfy.ObjectInfo{}, at: map[string]time.Time{}}

func (c *objectInfoCache) get(ctx context.Context, url string) (comfy.ObjectInfo, error) {
	c.mu.Lock()
	if time.Since(c.at[url]) < time.Minute && c.info[url] != nil {
		info := c.info[url]
		c.mu.Unlock()
		return info, nil
	}
	c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	info, err := comfy.NewClient(url).ObjectInfo(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.info[url], c.at[url] = info, time.Now()
	c.mu.Unlock()
	return info, nil
}

// imageWorkflows lists every workflow Argos can route: a template whose name
// is the model itself (one --workflow) or one of its aliases.
func (s *Server) imageWorkflows(ctx context.Context) ([]imageWorkflow, []string) {
	var list []imageWorkflow
	var problems []string
	for _, cm := range s.comfyModels() {
		if cm.err != nil {
			problems = append(problems, cm.err.Error())
			continue
		}
		info, err := comfyInfo.get(ctx, cm.comfyURL)
		if err != nil {
			problems = append(problems, err.Error())
		}
		aliases := map[string]bool{}
		for _, a := range s.cfg.Models[cm.model].Aliases {
			aliases[a] = true
		}
		names := make([]string, 0, len(cm.templates))
		for n := range cm.templates {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if !cm.single && !aliases[n] && n != cm.model {
				problems = append(problems, fmt.Sprintf("workflow %s is not an alias of %s, so Argos can't route it: add it to aliases", n, cm.model))
				continue
			}
			t := cm.templates[n]
			w := imageWorkflow{ID: n, ArgosModel: cm.model, Kind: t.Kind, Description: t.Description,
				Defaults: t.Defaults, Vars: t.Vars(), NeedsImage: t.Uses("image"), UsesPrompt: t.Uses("prompt")}
			if info != nil {
				w.Choices = t.Choices(info)
			}
			list = append(list, w)
		}
	}
	return list, problems
}

func (s *Server) galleryStore() *gallery.Store {
	dir := s.cfg.ImageGalleryDir
	if dir == "" {
		if db := os.Getenv("ARGOS_DB"); db != "" {
			dir = filepath.Join(filepath.Dir(db), "images")
		}
	}
	s.galleryMu.Lock()
	defer s.galleryMu.Unlock()
	if s.gallery == nil || s.gallery.Dir() != dir {
		s.gallery = gallery.New(dir)
	}
	return s.gallery
}

func (s *Server) handleImageWorkflows(w http.ResponseWriter, r *http.Request) {
	list, problems := s.imageWorkflows(r.Context())
	if list == nil {
		list = []imageWorkflow{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workflows": list, "problems": problems, "gallery_dir": s.galleryStore().Dir(),
	})
}

type imageGenRequest struct {
	Model          string         `json:"model"`
	Prompt         string         `json:"prompt"`
	NegativePrompt string         `json:"negative_prompt,omitempty"`
	N              int            `json:"n,omitempty"`
	Size           string         `json:"size,omitempty"`
	Seed           *int64         `json:"seed,omitempty"`
	Vars           map[string]any `json:"vars,omitempty"`
	Source         string         `json:"source,omitempty"` // gallery id used as the input picture
	Image          string         `json:"image,omitempty"`  // or an uploaded picture, base64 / data URL
}

func imgError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": msg})
}

func (s *Server) handleImageGenerate(w http.ResponseWriter, r *http.Request) {
	var req imageGenRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 48<<20)).Decode(&req); err != nil {
		imgError(w, http.StatusBadRequest, "the body must be JSON: "+err.Error())
		return
	}
	list, _ := s.imageWorkflows(r.Context())
	var wf *imageWorkflow
	for i := range list {
		if list[i].ID == req.Model {
			wf = &list[i]
		}
	}
	if wf == nil {
		imgError(w, http.StatusNotFound, fmt.Sprintf("no image workflow named %q", req.Model))
		return
	}
	store := s.galleryStore()

	var input []byte
	switch {
	case req.Source != "":
		if !gallery.ValidID(req.Source) {
			imgError(w, http.StatusBadRequest, "source is not a gallery id")
			return
		}
		e, ok := store.Get(req.Source)
		if !ok || !strings.HasPrefix(e.Mime, "image/") {
			imgError(w, http.StatusNotFound, "source picture not found in the gallery")
			return
		}
		data, err := os.ReadFile(store.Path(e.File))
		if err != nil {
			imgError(w, http.StatusInternalServerError, err.Error())
			return
		}
		input = data
	case req.Image != "":
		raw := req.Image
		if _, rest, ok := strings.Cut(raw, ","); ok && strings.HasPrefix(raw, "data:") {
			raw = rest
		}
		data, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			imgError(w, http.StatusBadRequest, "image must be base64 or a data: URL")
			return
		}
		input = data
	}
	if wf.NeedsImage && input == nil {
		imgError(w, http.StatusBadRequest, wf.ID+" needs a picture: upload one or pick one from the gallery")
		return
	}

	path, body, ctype, err := buildImageCall(wf, &req, input)
	if err != nil {
		imgError(w, http.StatusBadRequest, err.Error())
		return
	}
	inner, err := http.NewRequestWithContext(r.Context(), http.MethodPost, path, body)
	if err != nil {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	inner.Header = r.Header.Clone()
	inner.Header.Set("Content-Type", ctype)
	inner.Header.Del("Content-Length")
	inner.Header.Del("Accept-Encoding")
	inner.RemoteAddr = r.RemoteAddr
	start := time.Now()
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, inner)
	took := time.Since(start)
	if rec.Code != http.StatusOK {
		imgError(w, rec.Code, upstreamMessage(rec.Body.Bytes()))
		return
	}
	var resp struct {
		Data []struct {
			B64JSON  string `json:"b64_json"`
			B64Data  string `json:"b64_data"`
			MimeType string `json:"mime_type"`
			Seed     int64  `json:"seed"`
			Preview  string `json:"preview_b64"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		imgError(w, http.StatusBadGateway, "the workflow answered something that isn't JSON")
		return
	}
	batch := gallery.NewID(time.Now())
	saveErr := ""
	var entries []gallery.Entry
	for _, d := range resp.Data {
		b64, mime := d.B64JSON, "image/png"
		if wf.Kind == comfy.KindMesh {
			b64, mime = d.B64Data, d.MimeType
		}
		data, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			continue
		}
		var preview []byte
		if d.Preview != "" {
			preview, _ = base64.StdEncoding.DecodeString(d.Preview)
		}
		e := &gallery.Entry{Kind: string(wf.Kind), Model: wf.ID, Prompt: req.Prompt, Negative: req.NegativePrompt,
			Seed: d.Seed, Size: req.Size, Vars: req.Vars, Source: req.Source, Batch: batch, Mime: mime,
			Duration: took.Milliseconds() / int64(max(1, len(resp.Data)))}
		if err := store.Save(e, data, preview); err != nil {
			saveErr = "made, but not kept in the gallery: " + err.Error()
			e.File = ""
		}
		entries = append(entries, *e)
	}
	if entries == nil {
		entries = []gallery.Entry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"batch": batch, "entries": entries, "warning": saveErr, "took_ms": took.Milliseconds()})
}

// buildImageCall turns the page's request into the /v1 call for the workflow.
func buildImageCall(wf *imageWorkflow, req *imageGenRequest, input []byte) (string, io.Reader, string, error) {
	n := req.N
	if n <= 0 {
		n = 1
	}
	if n > comfy.MaxN {
		return "", nil, "", fmt.Errorf("at most %d at once", comfy.MaxN)
	}
	if wf.Kind == comfy.KindImage && input != nil {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		mw.WriteField("model", wf.ID)
		mw.WriteField("prompt", req.Prompt)
		mw.WriteField("n", strconv.Itoa(n))
		if req.NegativePrompt != "" {
			mw.WriteField("negative_prompt", req.NegativePrompt)
		}
		if req.Size != "" {
			mw.WriteField("size", req.Size)
		}
		if req.Seed != nil {
			mw.WriteField("seed", strconv.FormatInt(*req.Seed, 10))
		}
		if len(req.Vars) > 0 {
			v, _ := json.Marshal(req.Vars)
			mw.WriteField("vars", string(v))
		}
		fw, _ := mw.CreateFormFile("image", "input.png")
		fw.Write(input)
		mw.Close()
		return "/v1/images/edits", &buf, mw.FormDataContentType(), nil
	}
	body := map[string]any{"model": wf.ID, "prompt": req.Prompt, "n": n}
	if req.NegativePrompt != "" {
		body["negative_prompt"] = req.NegativePrompt
	}
	if req.Size != "" {
		body["size"] = req.Size
	}
	if req.Seed != nil {
		body["seed"] = *req.Seed
	}
	if len(req.Vars) > 0 {
		body["vars"] = req.Vars
	}
	path := "/v1/images/generations"
	if wf.Kind == comfy.KindMesh {
		path = "/v1/meshes/generations"
		if input != nil {
			body["image"] = base64.StdEncoding.EncodeToString(input)
		}
	}
	b, _ := json.Marshal(body)
	return path, bytes.NewReader(b), "application/json", nil
}

// upstreamMessage pulls a readable message out of an error answer.
func upstreamMessage(b []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(b, &e) == nil {
		switch x := e.Error.(type) {
		case string:
			return x
		case map[string]any:
			if m, ok := x["message"].(string); ok {
				return m
			}
		}
	}
	s := strings.TrimSpace(string(b))
	if len(s) > 500 {
		s = s[:500]
	}
	if s == "" {
		return "the workflow failed without saying why"
	}
	return s
}

func (s *Server) handleImageList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := gallery.Filter{Kind: q.Get("kind"), Model: q.Get("model"), Batch: q.Get("batch"), Before: q.Get("before"), Limit: 60}
	f.MinStars, _ = strconv.Atoi(q.Get("min_stars"))
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 500 {
		f.Limit = n
	}
	store := s.galleryStore()
	if store.Dir() == "" {
		writeJSON(w, http.StatusOK, map[string]any{"entries": []gallery.Entry{}, "total": 0,
			"warning": "no gallery folder: set imageGalleryDir in the config"})
		return
	}
	list, total, err := store.List(f)
	if err != nil {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []gallery.Entry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": list, "total": total})
}

func (s *Server) imageEntry(w http.ResponseWriter, r *http.Request) (gallery.Entry, *gallery.Store, bool) {
	id := r.PathValue("id")
	store := s.galleryStore()
	if !gallery.ValidID(id) {
		imgError(w, http.StatusBadRequest, "not a gallery id")
		return gallery.Entry{}, nil, false
	}
	e, ok := store.Get(id)
	if !ok {
		imgError(w, http.StatusNotFound, "not in the gallery")
		return gallery.Entry{}, nil, false
	}
	return e, store, true
}

func (s *Server) handleImageFile(w http.ResponseWriter, r *http.Request) {
	e, store, ok := s.imageEntry(w, r)
	if !ok {
		return
	}
	name, mime := e.File, e.Mime
	switch r.PathValue("which") {
	case "file":
	case "preview":
		name, mime = e.Preview, "image/png"
	default:
		http.NotFound(w, r)
		return
	}
	if name == "" {
		imgError(w, http.StatusNotFound, "this entry has no such file")
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	if r.URL.Query().Get("download") != "" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", e.Model+"-"+strconv.FormatInt(e.Seed, 10)+filepath.Ext(name)))
	}
	http.ServeFile(w, r, store.Path(name))
}

func (s *Server) handleImageRate(w http.ResponseWriter, r *http.Request) {
	e, store, ok := s.imageEntry(w, r)
	if !ok {
		return
	}
	var body struct {
		Stars *int    `json:"stars"`
		Note  *string `json:"note"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		imgError(w, http.StatusBadRequest, "send {\"stars\": 0-5, \"note\": \"...\"}")
		return
	}
	updated, err := store.Rate(e.ID, body.Stars, body.Note)
	if err != nil {
		imgError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleImageDelete(w http.ResponseWriter, r *http.Request) {
	e, store, ok := s.imageEntry(w, r)
	if !ok {
		return
	}
	if err := store.Delete(e.ID); err != nil && !errors.Is(err, os.ErrNotExist) {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": e.ID})
}
