package comfy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Limits on what one request may ask for.
const (
	MaxN       = 16
	maxSide    = 2048
	maxBody    = 48 << 20
	maxVarText = 4000
)

// Server answers /v1/images/generations, /v1/images/edits and
// /v1/meshes/generations from saved templates.
type Server struct {
	Client    *Client
	Templates map[string]*Template
	// Single is set when the bridge was started with one template: every
	// request uses it, whatever model name Argos passes on.
	Single  *Template
	Timeout time.Duration
	Log     *log.Logger
}

// Handler returns the bridge's routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("GET /v1/models", s.models)
	mux.HandleFunc("POST /v1/images/generations", func(w http.ResponseWriter, r *http.Request) { s.generate(w, r, KindImage) })
	mux.HandleFunc("POST /v1/meshes/generations", func(w http.ResponseWriter, r *http.Request) { s.generate(w, r, KindMesh) })
	mux.HandleFunc("POST /v1/images/edits", s.edit)
	return mux
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.Client.Health(ctx); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	w.Write([]byte("ok"))
}

func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	type entry struct {
		ID          string         `json:"id"`
		Object      string         `json:"object"`
		OwnedBy     string         `json:"owned_by"`
		Kind        Kind           `json:"kind"`
		Description string         `json:"description,omitempty"`
		Vars        []string       `json:"vars"`
		Defaults    map[string]any `json:"defaults"`
	}
	var list []entry
	for _, t := range s.all() {
		list = append(list, entry{ID: t.Name, Object: "model", OwnedBy: "comfyui", Kind: t.Kind, Description: t.Description, Vars: t.Vars(), Defaults: t.Defaults})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": list})
}

func (s *Server) all() []*Template {
	if s.Single != nil {
		return []*Template{s.Single}
	}
	out := make([]*Template, 0, len(s.Templates))
	for _, t := range s.Templates {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) pick(model string, kind Kind) (*Template, error) {
	t := s.Single
	if t == nil {
		t = s.Templates[model]
	}
	if t == nil {
		var names []string
		for _, x := range s.all() {
			if x.Kind == kind {
				names = append(names, x.Name)
			}
		}
		return nil, fmt.Errorf("no workflow named %q: use one of %s", model, strings.Join(names, ", "))
	}
	if t.Kind != kind {
		other := "/v1/meshes/generations"
		if t.Kind == KindImage {
			other = "/v1/images/generations"
		}
		return nil, fmt.Errorf("%s makes a %s: call %s", t.Name, t.Kind, other)
	}
	return t, nil
}

// request is the union of the OpenAI image request and the extras the
// templates take. Unknown fields (quality, style, user) are ignored.
type request struct {
	Model          string         `json:"model"`
	Prompt         string         `json:"prompt"`
	NegativePrompt string         `json:"negative_prompt"`
	N              int            `json:"n"`
	Size           string         `json:"size"`
	ResponseFormat string         `json:"response_format"`
	Seed           *int64         `json:"seed"`
	Steps          *int           `json:"steps"`
	CFG            *float64       `json:"cfg_scale"`
	Image          string         `json:"image"` // meshes: data URL or base64
	Vars           map[string]any `json:"vars"`

	imageData []byte
}

func (s *Server) generate(w http.ResponseWriter, r *http.Request, kind Kind) {
	var req request
	if err := json.NewDecoder(io.LimitReader(r.Body, maxBody)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "the body must be JSON: "+err.Error())
		return
	}
	if req.Image != "" {
		data, err := decodeImage(req.Image)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		req.imageData = data
	}
	s.run(w, r, kind, &req)
}

func (s *Server) edit(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxBody); err != nil {
		writeErr(w, http.StatusBadRequest, "send multipart/form-data with an image: "+err.Error())
		return
	}
	req := request{
		Model:          r.FormValue("model"),
		Prompt:         r.FormValue("prompt"),
		NegativePrompt: r.FormValue("negative_prompt"),
		Size:           r.FormValue("size"),
		ResponseFormat: r.FormValue("response_format"),
	}
	if v := r.FormValue("n"); v != "" {
		req.N, _ = strconv.Atoi(v)
	}
	if v := r.FormValue("seed"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			req.Seed = &n
		}
	}
	if v := r.FormValue("vars"); v != "" {
		if err := json.Unmarshal([]byte(v), &req.Vars); err != nil {
			writeErr(w, http.StatusBadRequest, "vars must be a JSON object")
			return
		}
	}
	for _, field := range []string{"image", "image[]"} {
		if fhs := r.MultipartForm.File[field]; len(fhs) > 0 {
			f, err := fhs[0].Open()
			if err == nil {
				req.imageData, _ = io.ReadAll(io.LimitReader(f, maxBody))
				f.Close()
			}
			break
		}
	}
	if len(req.imageData) == 0 {
		writeErr(w, http.StatusBadRequest, "no image: send the picture as the image field")
		return
	}
	s.run(w, r, KindImage, &req)
}

// vals turns a request into template values, refusing anything the template
// does not take.
func (s *Server) vals(t *Template, req *request) (map[string]any, error) {
	if strings.TrimSpace(req.Prompt) == "" && t.Uses("prompt") {
		return nil, errors.New("prompt is required")
	}
	vals := map[string]any{}
	for k, v := range req.Vars {
		if k == "image" || k == "seed" {
			return nil, fmt.Errorf("vars.%s can't be set: send %s on its own", k, k)
		}
		if !t.Settable(k) {
			return nil, fmt.Errorf("%s doesn't take vars.%s; it takes %s", t.Name, k, strings.Join(settable(t), ", "))
		}
		switch x := v.(type) {
		case string:
			if len(x) > maxVarText {
				return nil, fmt.Errorf("vars.%s is too long", k)
			}
		case float64, bool:
		default:
			return nil, fmt.Errorf("vars.%s must be text, a number or true/false", k)
		}
		vals[k] = v
	}
	vals["prompt"] = req.Prompt
	if req.NegativePrompt != "" {
		vals["negative"] = req.NegativePrompt
	} else if _, ok := t.Defaults["negative"]; !ok {
		vals["negative"] = ""
	}
	if req.Steps != nil {
		if *req.Steps < 1 || *req.Steps > 150 {
			return nil, errors.New("steps must be 1 to 150")
		}
		vals["steps"] = *req.Steps
	}
	if req.CFG != nil {
		vals["cfg"] = *req.CFG
	}
	if req.Size != "" && req.Size != "auto" {
		wd, ht, err := parseSize(req.Size)
		if err != nil {
			return nil, err
		}
		vals["width"], vals["height"] = wd, ht
	}
	for _, k := range []string{"width", "height"} {
		if _, ok := vals[k]; !ok {
			if _, ok := t.Defaults[k]; !ok {
				vals[k] = 1024
			}
		}
	}
	if t.Uses("image") && req.imageData == nil {
		return nil, fmt.Errorf("%s needs an input image", t.Name)
	}
	return vals, nil
}

func settable(t *Template) []string {
	var out []string
	for k := range t.Defaults {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func parseSize(s string) (int, int, error) {
	a, b, ok := strings.Cut(strings.ToLower(s), "x")
	wd, err1 := strconv.Atoi(a)
	ht, err2 := strconv.Atoi(b)
	if !ok || err1 != nil || err2 != nil || wd < 64 || ht < 64 || wd > maxSide || ht > maxSide {
		return 0, 0, fmt.Errorf("size %q: use WIDTHxHEIGHT, each 64 to %d", s, maxSide)
	}
	// latents are 1/8 of the picture
	return wd / 8 * 8, ht / 8 * 8, nil
}

type item struct {
	B64JSON  string `json:"b64_json,omitempty"`
	URL      string `json:"url,omitempty"`
	B64Data  string `json:"b64_data,omitempty"`
	MimeType string `json:"mime_type,omitempty"`
	Filename string `json:"filename,omitempty"`
	Seed     int64  `json:"seed"`
	// Preview is the picture a mesh was made from (base64 PNG), so a caller
	// can show a row of candidates without opening every mesh.
	Preview string `json:"preview_b64,omitempty"`
}

func (s *Server) run(w http.ResponseWriter, r *http.Request, kind Kind, req *request) {
	t, err := s.pick(req.Model, kind)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	vals, err := s.vals(t, req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	n := req.N
	if n <= 0 {
		n = 1
	}
	if n > MaxN {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("n is at most %d", MaxN))
		return
	}
	ctx := r.Context()
	if s.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, s.Timeout)
		defer cancel()
	}
	if req.imageData != nil {
		name, err := s.Client.Upload(ctx, req.imageData)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		vals["image"] = name
	}
	// TripoSG takes seeds up to 2^32-1, and n counts up from this one
	seed := rand.Int64N(1<<32 - MaxN)
	if req.Seed != nil {
		seed = *req.Seed
	}
	start := time.Now()
	var data []item
	for i := 0; i < n; i++ {
		vals["seed"] = seed + int64(i)
		got, err := s.once(ctx, t, vals, kind, req.ResponseFormat)
		if err != nil {
			code := http.StatusBadGateway
			switch {
			case IsJobError(err):
				code = http.StatusUnprocessableEntity
			case errors.Is(err, context.DeadlineExceeded):
				code = http.StatusGatewayTimeout
				err = fmt.Errorf("ComfyUI took longer than %s; raise argos-comfy --timeout or lower steps", s.Timeout)
			}
			writeErr(w, code, err.Error())
			return
		}
		data = append(data, got...)
	}
	if s.Log != nil {
		s.Log.Printf("%s: %d %s(s) in %s", t.Name, len(data), kind, time.Since(start).Round(time.Millisecond))
	}
	writeJSON(w, http.StatusOK, map[string]any{"created": time.Now().Unix(), "data": data})
}

func (s *Server) once(ctx context.Context, t *Template, vals map[string]any, kind Kind, format string) ([]item, error) {
	wf, err := t.Fill(vals)
	if err != nil {
		return nil, &JobError{Msg: err.Error()}
	}
	id, err := s.Client.Queue(ctx, wf)
	if err != nil {
		return nil, err
	}
	files, err := s.Client.Wait(ctx, id)
	if err != nil {
		return nil, err
	}
	seed, _ := vals["seed"].(int64)
	var preview string
	var out []item
	for _, f := range pickFiles(files, t, kind) {
		b, err := s.Client.Fetch(ctx, f)
		if err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(b)
		if kind == KindImage {
			if format == "url" {
				out = append(out, item{URL: "data:" + MimeType(f.Ext()) + ";base64," + enc, Seed: seed})
			} else {
				out = append(out, item{B64JSON: enc, Seed: seed})
			}
			continue
		}
		out = append(out, item{B64Data: enc, MimeType: MimeType(f.Ext()), Filename: f.Filename, Seed: seed})
	}
	if len(out) == 0 {
		return nil, &JobError{Msg: fmt.Sprintf("the workflow ran but saved no %s: check that it ends in a Save node", kind)}
	}
	if kind == KindMesh && t.PreviewNode != "" {
		for _, f := range files {
			if f.Node == t.PreviewNode && imageExts[f.Ext()] != "" {
				if b, err := s.Client.Fetch(ctx, f); err == nil {
					preview = base64.StdEncoding.EncodeToString(b)
				}
				break
			}
		}
		for i := range out {
			out[i].Preview = preview
		}
	}
	return out, nil
}

// pickFiles keeps the files the caller asked for: the output node's (when the
// template names one), of the right kind, saved outputs before temp previews.
func pickFiles(files []File, t *Template, kind Kind) []File {
	want := imageExts
	if kind == KindMesh {
		want = meshExts
	}
	var saved, temp []File
	for _, f := range files {
		if t.OutputNode != "" && f.Node != t.OutputNode {
			continue
		}
		if _, ok := want[f.Ext()]; !ok {
			continue
		}
		if f.Type == "temp" {
			temp = append(temp, f)
		} else {
			saved = append(saved, f)
		}
	}
	if len(saved) > 0 {
		return saved
	}
	return temp
}

func decodeImage(s string) ([]byte, error) {
	if strings.HasPrefix(s, "data:") {
		_, rest, ok := strings.Cut(s, ",")
		if !ok {
			return nil, errors.New("image: bad data URL")
		}
		s = rest
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, errors.New("image must be base64 or a data: URL")
	}
	return b, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"message": msg, "type": "comfyui"}})
}
