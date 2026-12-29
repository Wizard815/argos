package server

import (
	"archive/zip"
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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/comfy"
	"github.com/Wizard815/Argos/internal/gallery"
	"github.com/Wizard815/Argos/internal/objmesh"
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
//	POST   /api/images/upload           {image, title, from, ref} -> a gallery entry to use as input
//	POST   /api/images/bulk             {ids, action: rate|delete, stars}
//	GET    /api/images/zip?ids=a,b      the files of several entries as one zip
//	GET    /api/images/settings         clean-up settings
//	POST   /api/images/settings         {cleanup_stars, cleanup_days}
//	POST   /api/images/cleanup          {dry_run} -> how many it pruned (or would)
//	POST   /api/images/refine           {model, prompt, negative_prompt, note} -> a new prompt
//
// generate runs the request through Argos's own /v1 routes with the caller's
// headers, so keys, the activity log and model loading work as for any app.

// imageWorkflow is one workflow as the page sees it.
type imageWorkflow struct {
	ID          string              `json:"id"`
	ArgosModel  string              `json:"argos_model"`
	Kind        comfy.Kind          `json:"kind"`
	Label       string              `json:"label"`
	Description string              `json:"description,omitempty"`
	Defaults    map[string]any      `json:"defaults"`
	Vars        []string            `json:"vars"`
	Choices     map[string][]string `json:"choices,omitempty"`
	NeedsImage  bool                `json:"needs_image"`
	UsesPrompt  bool                `json:"uses_prompt"`
	// Engine is "comfyui" for an argos-comfy workflow or "sdcpp" for a
	// stable-diffusion.cpp model (sd-server), which takes no workflow.
	Engine string `json:"engine"`
}

// sdcppWorkflows lists every model whose cmd runs sd-server (locally or over
// ssh) as a picture kind. sd-server's /v1/images/generations reads prompt, n
// and size; Argos passes negative prompt, seed, steps and cfg in the prompt's
// <sd_cpp_extra_args> block, the way sd-server documents it.
func (s *Server) sdcppWorkflows() []imageWorkflow {
	ids := make([]string, 0, len(s.cfg.Models))
	for id := range s.cfg.Models {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []imageWorkflow
	for _, id := range ids {
		mc := s.cfg.Models[id]
		if !strings.Contains(mc.Cmd, "sd-server") || mc.Unlisted {
			continue
		}
		fields := strings.Fields(mc.Cmd)
		defaults := map[string]any{"negative": ""}
		if v, err := strconv.Atoi(cmdFlag(fields, "steps")); err == nil {
			defaults["steps"] = v
		} else {
			defaults["steps"] = 20
		}
		if v, err := strconv.ParseFloat(cmdFlag(fields, "cfg-scale"), 64); err == nil {
			defaults["cfg"] = v
		} else {
			defaults["cfg"] = 7.0
		}
		label := mc.Name
		if label == "" {
			label = id
		}
		out = append(out, imageWorkflow{ID: id, ArgosModel: id, Kind: comfy.KindImage, Label: label, Engine: "sdcpp",
			Description: label + " on stable-diffusion.cpp (sd-server). Steps and CFG start at the model's own --steps and --cfg-scale.",
			Defaults:    defaults, Vars: []string{"prompt", "negative", "seed", "width", "height", "steps", "cfg"}, UsesPrompt: true})
	}
	return out
}

// llamaMeshWorkflows lists chat models that write OBJ text (LLaMA-Mesh, found
// by "llama-mesh" in the id, name or cmd) as a text-to-3D kind. Argos asks the
// model through its own /v1/chat/completions and turns the answer into a GLB.
func (s *Server) llamaMeshWorkflows() []imageWorkflow {
	ids := make([]string, 0, len(s.cfg.Models))
	for id := range s.cfg.Models {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	var out []imageWorkflow
	for _, id := range ids {
		mc := s.cfg.Models[id]
		hay := strings.ToLower(id + " " + mc.Name + " " + mc.Cmd)
		if mc.Unlisted || !(strings.Contains(hay, "llama-mesh") || strings.Contains(hay, "llama_mesh") || strings.Contains(hay, "llamamesh")) {
			continue
		}
		label := mc.Name
		if label == "" {
			label = "3D from words (LLaMA-Mesh)"
		}
		out = append(out, imageWorkflow{ID: id, ArgosModel: id, Kind: comfy.KindMesh, Label: label, Engine: "llamamesh",
			Description: "A chat model that writes the mesh as OBJ text: simple low-poly shapes (furniture, props, tools), grey, no texture, no bones. Up to a few minutes per model.",
			Defaults:    map[string]any{"temperature": 0.9, "max_tokens": 4096},
			Vars:        []string{"prompt", "seed", "temperature", "max_tokens"}, UsesPrompt: true})
	}
	return out
}

type meshResult struct {
	glb, preview []byte
	seed         int64
}

// llamaMeshRun asks the model n times and keeps every answer that parses.
func (s *Server) llamaMeshRun(r *http.Request, wf *imageWorkflow, req *imageGenRequest) ([]meshResult, int, error) {
	n := max(1, req.N)
	if n > comfy.MaxN {
		return nil, http.StatusBadRequest, fmt.Errorf("at most %d at once", comfy.MaxN)
	}
	temp, maxTok := 0.9, 4096
	if v, ok := numVar(req.Vars["temperature"]); ok && v >= 0 && v <= 2 {
		temp = v
	}
	if v, ok := numVar(req.Vars["max_tokens"]); ok && v >= 256 && v <= 16384 {
		maxTok = int(v)
	}
	var out []meshResult
	var lastErr error
	for i := 0; i < n; i++ {
		body := map[string]any{"model": wf.ID, "temperature": temp, "max_tokens": maxTok, "stream": false,
			"messages": []any{map[string]any{"role": "user", "content": meshAsk(req.Prompt)}}}
		var seed int64
		if req.Seed != nil {
			seed = *req.Seed + int64(i)
			body["seed"] = seed
		}
		b, _ := json.Marshal(body)
		rec, err := s.innerCall(r, "/v1/chat/completions", bytes.NewReader(b), "application/json")
		if err != nil {
			return out, http.StatusInternalServerError, err
		}
		if rec.Code != http.StatusOK {
			return out, rec.Code, errors.New(upstreamMessage(rec.Body.Bytes()))
		}
		var resp struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Choices) == 0 {
			lastErr = errors.New("the model answered something that isn't a chat reply")
			continue
		}
		m, err := objmesh.Parse(resp.Choices[0].Message.Content)
		if err != nil {
			lastErr = err
			continue
		}
		out = append(out, meshResult{glb: m.GLB(), preview: m.Preview(512), seed: seed})
	}
	if len(out) == 0 && lastErr != nil {
		return nil, http.StatusBadGateway, lastErr
	}
	return out, http.StatusOK, nil
}

// meshAsk words the request the way LLaMA-Mesh was trained ("Create a 3D
// model of ..."), without doubling it when the prompt already says so.
func meshAsk(prompt string) string {
	p := strings.TrimSpace(prompt)
	if strings.HasPrefix(strings.ToLower(p), "create a 3d model of") {
		return p
	}
	return "Create a 3D model of " + p
}

// sdcppPrompt appends the settings sd-server can't take as fields.
func sdcppPrompt(req *imageGenRequest) string {
	extra := map[string]any{}
	if req.NegativePrompt != "" {
		extra["negative_prompt"] = req.NegativePrompt
	}
	if req.Seed != nil {
		extra["seed"] = *req.Seed
	}
	sample := map[string]any{}
	if v, ok := numVar(req.Vars["steps"]); ok && v > 0 {
		sample["sample_steps"] = int(v)
	}
	if v, ok := numVar(req.Vars["cfg"]); ok && v > 0 {
		sample["guidance"] = map[string]any{"txt_cfg": v}
	}
	if len(sample) > 0 {
		extra["sample_params"] = sample
	}
	// A prompt can't smuggle its own block in: only Argos writes one.
	prompt := strings.NewReplacer("<sd_cpp_extra_args>", "", "</sd_cpp_extra_args>", "").Replace(req.Prompt)
	if len(extra) == 0 {
		return prompt
	}
	b, _ := json.Marshal(extra)
	return prompt + " <sd_cpp_extra_args>" + string(b) + "</sd_cpp_extra_args>"
}

func numVar(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil
	}
	return 0, false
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
	list, problems, _ := s.imageWorkflowsStatus(ctx)
	return list, problems
}

// comfyLink says whether Argos reaches one ComfyUI. The page shows it as one
// short line instead of a raw dial error.
type comfyLink struct {
	Model string `json:"model"`
	URL   string `json:"url"`
	Up    bool   `json:"up"`
	Error string `json:"error,omitempty"`
}

func (s *Server) imageWorkflowsStatus(ctx context.Context) ([]imageWorkflow, []string, []comfyLink) {
	var list []imageWorkflow
	var problems []string
	var links []comfyLink
	for _, cm := range s.comfyModels() {
		if cm.err != nil {
			problems = append(problems, cm.err.Error())
			continue
		}
		info, err := comfyInfo.get(ctx, cm.comfyURL)
		link := comfyLink{Model: cm.model, URL: cm.comfyURL, Up: err == nil}
		if err != nil {
			link.Error = err.Error()
		}
		links = append(links, link)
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
			label := t.Label
			if label == "" {
				label = n
			}
			w := imageWorkflow{ID: n, ArgosModel: cm.model, Kind: t.Kind, Label: label, Description: t.Description, Engine: "comfyui",
				Defaults: t.Defaults, Vars: t.Vars(), NeedsImage: t.Uses("image"), UsesPrompt: t.Uses("prompt")}
			if info != nil {
				w.Choices = t.Choices(info)
			}
			list = append(list, w)
		}
	}
	list = append(list, s.sdcppWorkflows()...)
	list = append(list, s.llamaMeshWorkflows()...)
	return list, problems, links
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
	list, problems, links := s.imageWorkflowsStatus(r.Context())
	if list == nil {
		list = []imageWorkflow{}
	}
	if links == nil {
		links = []comfyLink{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workflows": list, "problems": problems, "comfy": links, "gallery_dir": s.galleryStore().Dir(),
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
	title, from, ref := "", "", ""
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
		title, from, ref = e.Title, e.From, e.Ref
		if title == "" {
			title = gallery.TitleFrom(e.Prompt)
		}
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

	type result struct {
		B64JSON  string `json:"b64_json"`
		B64Data  string `json:"b64_data"`
		MimeType string `json:"mime_type"`
		Seed     int64  `json:"seed"`
		Preview  string `json:"preview_b64"`
	}
	var resp struct {
		Data []result `json:"data"`
	}
	start := time.Now()
	if wf.Engine == "llamamesh" {
		if input != nil {
			imgError(w, http.StatusBadRequest, wf.Label+" makes 3D from words only")
			return
		}
		meshes, code, err := s.llamaMeshRun(r, wf, &req)
		if err != nil && len(meshes) == 0 {
			imgError(w, code, err.Error())
			return
		}
		for _, m := range meshes {
			resp.Data = append(resp.Data, result{B64Data: base64.StdEncoding.EncodeToString(m.glb), MimeType: "model/gltf-binary",
				Seed: m.seed, Preview: base64.StdEncoding.EncodeToString(m.preview)})
		}
	} else {
		path, body, ctype, err := buildImageCall(wf, &req, input)
		if err != nil {
			imgError(w, http.StatusBadRequest, err.Error())
			return
		}
		rec, err := s.innerCall(r, path, body, ctype)
		if err != nil {
			imgError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if rec.Code != http.StatusOK {
			imgError(w, rec.Code, upstreamMessage(rec.Body.Bytes()))
			return
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			imgError(w, http.StatusBadGateway, "the workflow answered something that isn't JSON")
			return
		}
	}
	took := time.Since(start)
	go store.AutoPrune(time.Now())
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
		// A workflow without a preview node (3D from a picture): show the
		// picture it was made from, so the gallery card isn't blank.
		if len(preview) == 0 && wf.Kind == comfy.KindMesh && http.DetectContentType(input) == "image/png" {
			preview = input
		}
		e := &gallery.Entry{Kind: string(wf.Kind), Model: wf.ID, Title: title, Prompt: req.Prompt, Negative: req.NegativePrompt,
			Seed: d.Seed, Size: req.Size, Vars: req.Vars, Source: req.Source, From: from, Ref: ref, MadeBy: "ai", Batch: batch, Mime: mime,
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

// innerCall runs a request through Argos's own routes with the caller's
// headers (key, priority), so it is logged and scheduled like any app's.
func (s *Server) innerCall(r *http.Request, path string, body io.Reader, ctype string) (*httptest.ResponseRecorder, error) {
	inner, err := http.NewRequestWithContext(r.Context(), http.MethodPost, path, body)
	if err != nil {
		return nil, err
	}
	inner.Header = r.Header.Clone()
	inner.Header.Set("Content-Type", ctype)
	inner.Header.Del("Content-Length")
	inner.Header.Del("Accept-Encoding")
	inner.RemoteAddr = r.RemoteAddr
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, inner)
	return rec, nil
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
	if wf.Engine == "sdcpp" {
		if input != nil {
			return "", nil, "", fmt.Errorf("%s makes pictures from words only here; use a ComfyUI kind for a picture", wf.Label)
		}
		body := map[string]any{"model": wf.ID, "prompt": sdcppPrompt(req), "n": n, "response_format": "b64_json"}
		if req.Size != "" {
			body["size"] = req.Size
		}
		b, _ := json.Marshal(body)
		return "/v1/images/generations", bytes.NewReader(b), "application/json", nil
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
	f := gallery.Filter{Kind: q.Get("kind"), Model: q.Get("model"), Batch: q.Get("batch"), Before: q.Get("before"), Limit: 60,
		SteamSafe: q.Get("steam_safe") == "1"}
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
	store.AutoPrune(time.Now())
	list, total, err := store.List(f)
	if err != nil {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if list == nil {
		list = []gallery.Entry{}
	}
	for i := range list {
		list[i].MadeBy = list[i].Maker()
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
		Title *string `json:"title"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		imgError(w, http.StatusBadRequest, "send {\"stars\": 0-5, \"note\": \"...\"}")
		return
	}
	updated, err := store.Rate(e.ID, body.Stars, body.Note, body.Title)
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

// maxBulk caps how many entries one bulk call or zip may touch.
const maxBulk = 500

func (s *Server) handleImageBulk(w http.ResponseWriter, r *http.Request) {
	var body struct {
		IDs    []string `json:"ids"`
		Action string   `json:"action"`
		Stars  int      `json:"stars"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		imgError(w, http.StatusBadRequest, "send {\"ids\": [...], \"action\": \"rate\" or \"delete\"}")
		return
	}
	if len(body.IDs) == 0 || len(body.IDs) > maxBulk {
		imgError(w, http.StatusBadRequest, fmt.Sprintf("pick 1 to %d entries", maxBulk))
		return
	}
	for _, id := range body.IDs {
		if !gallery.ValidID(id) {
			imgError(w, http.StatusBadRequest, "not a gallery id: "+id)
			return
		}
	}
	store := s.galleryStore()
	done := 0
	var failed []string
	for _, id := range body.IDs {
		var err error
		switch body.Action {
		case "rate":
			stars := body.Stars
			_, err = store.Rate(id, &stars, nil, nil)
		case "delete":
			err = store.Delete(id)
		default:
			imgError(w, http.StatusBadRequest, "action is rate or delete")
			return
		}
		if err != nil {
			failed = append(failed, id)
			continue
		}
		done++
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": done, "failed": failed})
}

func (s *Server) handleImageZip(w http.ResponseWriter, r *http.Request) {
	ids := strings.Split(r.URL.Query().Get("ids"), ",")
	if len(ids) == 0 || ids[0] == "" || len(ids) > maxBulk {
		imgError(w, http.StatusBadRequest, fmt.Sprintf("pick 1 to %d entries", maxBulk))
		return
	}
	store := s.galleryStore()
	var entries []gallery.Entry
	for _, id := range ids {
		if !gallery.ValidID(id) {
			imgError(w, http.StatusBadRequest, "not a gallery id: "+id)
			return
		}
		if e, ok := store.Get(id); ok && e.File != "" && !e.Pruned {
			entries = append(entries, e)
		}
	}
	if len(entries) == 0 {
		imgError(w, http.StatusNotFound, "none of those are in the gallery")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="argos-images.zip"`)
	zw := zip.NewWriter(w)
	for _, e := range entries {
		base := e.ID
		if t := fileSafe(e.Title); t != "" {
			base = t + "-" + e.ID
		}
		add := func(name, file string) {
			f, err := os.Open(store.Path(file))
			if err != nil {
				return
			}
			defer f.Close()
			if out, err := zw.Create(name); err == nil {
				io.Copy(out, f)
			}
		}
		add(base+filepath.Ext(e.File), e.File)
		if e.Preview != "" {
			add(base+"-preview.png", e.Preview)
		}
		if meta, err := json.MarshalIndent(e, "", "  "); err == nil {
			if out, err := zw.Create(base + ".json"); err == nil {
				out.Write(meta)
			}
		}
	}
	zw.Close()
}

// fileSafe keeps letters, digits and dashes of a name for a zip entry.
func fileSafe(t string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(t) {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case c == ' ' || c == '-' || c == '_':
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
		if b.Len() >= 40 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}

func (s *Server) handleImageSettings(w http.ResponseWriter, r *http.Request) {
	store := s.galleryStore()
	if r.Method == http.MethodPost {
		var st gallery.Settings
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&st); err != nil {
			imgError(w, http.StatusBadRequest, "send {\"cleanup_stars\": 0-4, \"cleanup_days\": 0-3650}")
			return
		}
		if err := store.SaveSettings(st); err != nil {
			imgError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	st := store.LoadSettings()
	n, _ := store.Prune(st.CleanupStars, time.Duration(st.CleanupDays)*24*time.Hour, time.Now(), true)
	writeJSON(w, http.StatusOK, map[string]any{"settings": st, "would_prune": n})
}

func (s *Server) handleImageCleanup(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DryRun bool `json:"dry_run"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<12)).Decode(&body)
	store := s.galleryStore()
	st := store.LoadSettings()
	if st.CleanupStars == 0 {
		imgError(w, http.StatusBadRequest, "clean-up is off: pick which stars to clean up first")
		return
	}
	n, err := store.Prune(st.CleanupStars, time.Duration(st.CleanupDays)*24*time.Hour, time.Now(), body.DryRun)
	if err != nil {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pruned": n, "dry_run": body.DryRun})
}

// refineSystem tells the chat model how to fold a note into a prompt.
const refineSystem = `You rewrite prompts for an image generator (Stable Diffusion XL).
You get the current prompt, the current negative prompt and a note from the person about what to change.
Keep what the note doesn't mention. Apply every change the note asks for.
Write prompts as short comma-separated phrases, most important first.
Answer with JSON only: {"prompt": "...", "negative_prompt": "..."}`

func (s *Server) handleImageRefine(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model    string `json:"model"`
		Prompt   string `json:"prompt"`
		Negative string `json:"negative_prompt"`
		Note     string `json:"note"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&body); err != nil {
		imgError(w, http.StatusBadRequest, "send {\"model\", \"prompt\", \"note\"}")
		return
	}
	if strings.TrimSpace(body.Note) == "" {
		imgError(w, http.StatusBadRequest, "write a note first: what should change?")
		return
	}
	if body.Model == "" {
		imgError(w, http.StatusBadRequest, "pick a chat model to rewrite the prompt")
		return
	}
	user := fmt.Sprintf("Prompt: %s\nNegative prompt: %s\nNote: %s", body.Prompt, body.Negative, body.Note)
	req, _ := json.Marshal(map[string]any{
		"model": body.Model, "temperature": 0.4, "max_tokens": 600, "stream": false,
		"messages": []map[string]string{{"role": "system", "content": refineSystem}, {"role": "user", "content": user}},
	})
	rec, err := s.innerCall(r, "/v1/chat/completions", bytes.NewReader(req), "application/json")
	if err != nil {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rec.Code != http.StatusOK {
		imgError(w, rec.Code, "the chat model failed: "+upstreamMessage(rec.Body.Bytes()))
		return
	}
	var resp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Choices) == 0 {
		imgError(w, http.StatusBadGateway, "the chat model answered something that isn't a chat reply")
		return
	}
	out, ok := parseRefine(resp.Choices[0].Message.Content)
	if !ok {
		imgError(w, http.StatusBadGateway, "the chat model didn't give back a prompt; try again or pick another model")
		return
	}
	if out.Negative == "" {
		out.Negative = body.Negative
	}
	writeJSON(w, http.StatusOK, map[string]any{"prompt": out.Prompt, "negative_prompt": out.Negative})
}

type refineOut struct {
	Prompt   string `json:"prompt"`
	Negative string `json:"negative_prompt"`
}

// parseRefine finds the JSON object in a model reply (models like to wrap it
// in code fences or thinking).
func parseRefine(text string) (refineOut, bool) {
	if i := strings.LastIndex(text, "</think>"); i >= 0 {
		text = text[i+len("</think>"):]
	}
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return refineOut{}, false
	}
	var out refineOut
	if err := json.Unmarshal([]byte(text[start:end+1]), &out); err != nil {
		return refineOut{}, false
	}
	out.Prompt = strings.TrimSpace(out.Prompt)
	out.Negative = strings.TrimSpace(out.Negative)
	return out, out.Prompt != ""
}

var appName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// handleImageUpload keeps a picture of the person's own in the gallery
// (model "upload"), so it can be an input for any number of runs.
func (s *Server) handleImageUpload(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Image string `json:"image"`
		Title string `json:"title"`
		From  string `json:"from"` // the app sending it, e.g. "drawtoasset"
		Ref   string `json:"ref"`  // that app's own name for it
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 48<<20)).Decode(&body); err != nil {
		imgError(w, http.StatusBadRequest, "send {\"image\": base64 or data URL}")
		return
	}
	raw := body.Image
	if _, rest, ok := strings.Cut(raw, ","); ok && strings.HasPrefix(raw, "data:") {
		raw = rest
	}
	data, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(data) == 0 {
		imgError(w, http.StatusBadRequest, "image must be base64 or a data: URL")
		return
	}
	mime := http.DetectContentType(data)
	if mime != "image/png" && mime != "image/jpeg" && mime != "image/webp" {
		imgError(w, http.StatusBadRequest, "use a PNG, JPEG or WebP picture")
		return
	}
	title := strings.TrimSpace(body.Title)
	if i := strings.LastIndex(title, "."); i > 0 {
		title = title[:i]
	}
	if len(title) > 80 || strings.ContainsAny(title, "\r\n") {
		title = ""
	}
	store := s.galleryStore()
	if store.Dir() == "" {
		imgError(w, http.StatusBadRequest, "no gallery folder: set imageGalleryDir in the config")
		return
	}
	from, ref := strings.TrimSpace(body.From), strings.TrimSpace(body.Ref)
	if !appName.MatchString(from) && from != "" {
		imgError(w, http.StatusBadRequest, "from is an app name: letters, digits, . _ - (up to 40)")
		return
	}
	if len(ref) > 200 || strings.ContainsAny(ref, "\r\n") {
		imgError(w, http.StatusBadRequest, "ref is one line of up to 200 characters")
		return
	}
	e := &gallery.Entry{Kind: "image", Model: "upload", Title: title, From: from, Ref: ref, MadeBy: "you", Mime: mime, Batch: gallery.NewID(time.Now())}
	if err := store.Save(e, data, nil); err != nil {
		imgError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, e)
}
