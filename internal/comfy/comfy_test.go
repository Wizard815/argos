package comfy

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeComfy is a stand-in ComfyUI: it records queued workflows and finishes
// each with the outputs its kind would save.
type fakeComfy struct {
	mu       sync.Mutex
	queued   []map[string]any
	uploads  []string
	freed    int
	cancels  int
	fail     string // execution error message
	refuse   bool   // validation error
	hold     bool   // never finish
	mesh     bool
	next     int
	finished map[string]bool
}

func (f *fakeComfy) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /system_stats", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) })
	mux.HandleFunc("POST /upload/image", func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(1 << 20)
		_, fh, _ := r.FormFile("image")
		f.mu.Lock()
		f.uploads = append(f.uploads, fh.Filename)
		f.mu.Unlock()
		json.NewEncoder(w).Encode(map[string]string{"name": fh.Filename, "subfolder": "", "type": "input"})
	})
	mux.HandleFunc("POST /prompt", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Prompt map[string]any `json:"prompt"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.refuse {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"Prompt outputs failed validation","details":""},"node_errors":{"4":{"class_type":"CheckpointLoaderSimple","errors":[{"message":"Value not in list","details":"ckpt_name: 'x.safetensors' not in []"}]}}}`))
			return
		}
		f.queued = append(f.queued, body.Prompt)
		f.next++
		json.NewEncoder(w).Encode(map[string]any{"prompt_id": "p" + string(rune('0'+f.next)), "number": f.next})
	})
	mux.HandleFunc("GET /history/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.hold {
			w.Write([]byte(`{}`))
			return
		}
		if f.fail != "" {
			json.NewEncoder(w).Encode(map[string]any{id: map[string]any{
				"status":  map[string]any{"status_str": "error", "completed": false, "messages": [][]any{{"execution_start", map[string]any{}}, {"execution_error", map[string]any{"node_id": "6", "node_type": "TripoSGImageToMeshROCm", "exception_message": f.fail}}}},
				"outputs": map[string]any{}}})
			return
		}
		outputs := map[string]any{
			"9": map[string]any{"images": []map[string]string{{"filename": id + ".png", "subfolder": "argos", "type": "output"}}},
			"8": map[string]any{"images": []map[string]string{{"filename": id + "-preview.png", "subfolder": "", "type": "temp"}}},
		}
		if f.mesh {
			outputs["12"] = map[string]any{"3d": []map[string]string{{"filename": id + ".glb", "subfolder": "3d", "type": "output"}}, "camera_info": []any{nil}, "model_3d_info": []any{}}
		}
		json.NewEncoder(w).Encode(map[string]any{id: map[string]any{
			"status":  map[string]any{"status_str": "success", "completed": true, "messages": [][]any{}},
			"outputs": outputs}})
	})
	mux.HandleFunc("GET /view", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("bytes-of-" + r.URL.Query().Get("filename")))
	})
	mux.HandleFunc("POST /free", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.freed++
		f.mu.Unlock()
	})
	mux.HandleFunc("POST /api/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.cancels++
		f.mu.Unlock()
		w.Write([]byte(`{"cancelled":true}`))
	})
	mux.HandleFunc("GET /object_info", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"CheckpointLoaderSimple":{},"KSampler":{},"SaveImage":{}}`))
	})
	return mux
}

const pixelTemplate = `{
  "kind": "image",
  "defaults": {"steps": 20, "cfg": 6.5, "lora": "pixel-art-xl.safetensors", "style": "pixel art"},
  "output_node": "9",
  "workflow": {
    "4": {"class_type": "CheckpointLoaderSimple", "inputs": {"ckpt_name": "sdxl.safetensors"}},
    "6": {"class_type": "CLIPTextEncode", "inputs": {"text": "{{style}}, {{prompt}}", "clip": ["4", 1]}},
    "5": {"class_type": "EmptyLatentImage", "inputs": {"width": "{{width}}", "height": "{{height}}", "batch_size": 1}},
    "3": {"class_type": "KSampler", "inputs": {"seed": "{{seed}}", "steps": "{{steps}}", "cfg": "{{cfg}}", "model": ["4", 0], "latent_image": ["5", 0]}},
    "8": {"class_type": "PreviewImage", "inputs": {"images": ["3", 0]}},
    "9": {"class_type": "SaveImage", "inputs": {"filename_prefix": "argos/pixel", "images": ["3", 0]}}
  }
}`

const meshTemplate = `{
  "kind": "mesh",
  "defaults": {"octree_depth": 8},
  "preview_node": "9",
  "workflow": {
    "1": {"class_type": "LoadImage", "inputs": {"image": "{{image}}"}},
    "6": {"class_type": "TripoSGImageToMeshROCm", "inputs": {"image": ["1", 0], "seed": "{{seed}}", "octree_depth": "{{octree_depth}}"}},
    "9": {"class_type": "SaveImage", "inputs": {"images": ["1", 0]}},
    "12": {"class_type": "SaveGLB", "inputs": {"mesh": ["6", 0], "filename_prefix": "3d/argos"}}
  }
}`

func setup(t *testing.T, f *fakeComfy, templates map[string]string) (*httptest.Server, *Server) {
	t.Helper()
	comfySrv := httptest.NewServer(f.handler())
	t.Cleanup(comfySrv.Close)
	dir := t.TempDir()
	for name, body := range templates {
		os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0o644)
	}
	ts, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	c := NewClient(comfySrv.URL)
	c.Poll = 5 * time.Millisecond
	s := &Server{Client: c, Templates: ts, Timeout: 5 * time.Second}
	bridge := httptest.NewServer(s.Handler())
	t.Cleanup(bridge.Close)
	return bridge, s
}

func post(t *testing.T, url string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func errMsg(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["message"].(string)
	return s
}

func TestComfy_TemplateFillKeepsTypes(t *testing.T) {
	tp, err := ParseTemplate([]byte(pixelTemplate))
	if err != nil {
		t.Fatal(err)
	}
	wf, err := tp.Fill(map[string]any{"prompt": "a wizard", "seed": int64(7), "width": 512, "height": 768})
	if err != nil {
		t.Fatal(err)
	}
	ks := wf["3"].(map[string]any)["inputs"].(map[string]any)
	if ks["seed"] != int64(7) || ks["steps"] != float64(20) || ks["cfg"] != 6.5 {
		t.Fatalf("numbers should stay numbers: %#v", ks)
	}
	if got := wf["6"].(map[string]any)["inputs"].(map[string]any)["text"]; got != "pixel art, a wizard" {
		t.Fatalf("text = %v", got)
	}
	// links stay links
	if l := wf["3"].(map[string]any)["inputs"].(map[string]any)["model"].([]any); l[0] != "4" {
		t.Fatalf("link = %v", l)
	}
	// the template itself is untouched
	if tp.Workflow["3"]["inputs"].(map[string]any)["seed"] != "{{seed}}" {
		t.Fatal("Fill changed the template")
	}
}

func TestComfy_TemplateRejectsBadFiles(t *testing.T) {
	cases := map[string]string{
		"ui workflow":   `{"workflow": {"1": {"type": "KSampler"}}}`,
		"no default":    `{"workflow": {"1": {"class_type": "X", "inputs": {"a": "{{mystery}}"}}}}`,
		"no workflow":   `{"kind": "image"}`,
		"bad kind":      `{"kind": "video", "workflow": {"1": {"class_type": "X", "inputs": {}}}}`,
		"missing node":  `{"output_node": "99", "workflow": {"1": {"class_type": "X", "inputs": {}}}}`,
		"not even json": `nope`,
	}
	for name, body := range cases {
		if _, err := ParseTemplate([]byte(body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestComfy_GenerateImages(t *testing.T) {
	f := &fakeComfy{}
	bridge, _ := setup(t, f, map[string]string{"img-pixel": pixelTemplate})
	code, out := post(t, bridge.URL+"/v1/images/generations", map[string]any{
		"model": "img-pixel", "prompt": "a dwarf cleric", "n": 2, "size": "512x512", "seed": 100,
		"vars": map[string]any{"style": "16-bit pixel art"},
	})
	if code != 200 {
		t.Fatalf("code %d: %v", code, out)
	}
	data := out["data"].([]any)
	if len(data) != 2 {
		t.Fatalf("want 2 images (output node only), got %d", len(data))
	}
	first := data[0].(map[string]any)
	b, _ := base64.StdEncoding.DecodeString(first["b64_json"].(string))
	if string(b) != "bytes-of-p1.png" {
		t.Fatalf("image bytes = %q", b)
	}
	if first["seed"] != float64(100) || data[1].(map[string]any)["seed"] != float64(101) {
		t.Fatalf("seeds should count up from the given one: %v", data)
	}
	if len(f.queued) != 2 {
		t.Fatalf("queued %d jobs", len(f.queued))
	}
	in := f.queued[0]["5"].(map[string]any)["inputs"].(map[string]any)
	if in["width"] != float64(512) {
		t.Fatalf("width = %v", in["width"])
	}
	if txt := f.queued[0]["6"].(map[string]any)["inputs"].(map[string]any)["text"]; txt != "16-bit pixel art, a dwarf cleric" {
		t.Fatalf("text = %v", txt)
	}
}

func TestComfy_URLFormatIsDataURL(t *testing.T) {
	bridge, _ := setup(t, &fakeComfy{}, map[string]string{"img-pixel": pixelTemplate})
	_, out := post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x", "response_format": "url"})
	u := out["data"].([]any)[0].(map[string]any)["url"].(string)
	if !strings.HasPrefix(u, "data:image/png;base64,") {
		t.Fatalf("url = %s", u)
	}
}

func TestComfy_CallersCannotSendWorkflowsOrUnknownVars(t *testing.T) {
	f := &fakeComfy{}
	bridge, _ := setup(t, f, map[string]string{"img-pixel": pixelTemplate})
	for _, vars := range []map[string]any{
		{"ckpt_name": "../../secret"},                // not a template variable
		{"image": "someone-elses.png"},               // set only by an upload
		{"style": map[string]any{"class_type": "X"}}, // nodes smuggled in a value
	} {
		code, out := post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x", "vars": vars})
		if code != 400 {
			t.Errorf("vars %v: code %d %v", vars, code, out)
		}
	}
	code, _ := post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x", "workflow": map[string]any{"1": map[string]any{"class_type": "Evil"}}})
	if code != 200 {
		t.Fatalf("an extra workflow field is ignored, got %d", code)
	}
	if _, ok := f.queued[0]["1"]; ok {
		t.Fatal("a caller's workflow reached ComfyUI")
	}
}

func TestComfy_RequestChecks(t *testing.T) {
	bridge, _ := setup(t, &fakeComfy{}, map[string]string{"img-pixel": pixelTemplate, "mesh-image": meshTemplate})
	cases := []struct {
		path string
		body map[string]any
		code int
		want string
	}{
		{"/v1/images/generations", map[string]any{"model": "img-pixel"}, 400, "prompt is required"},
		{"/v1/images/generations", map[string]any{"model": "nope", "prompt": "x"}, 404, "img-pixel"},
		{"/v1/images/generations", map[string]any{"model": "mesh-image", "prompt": "x"}, 404, "/v1/meshes/generations"},
		{"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x", "n": 99}, 400, "at most"},
		{"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x", "size": "9000x10"}, 400, "WIDTHxHEIGHT"},
		{"/v1/meshes/generations", map[string]any{"model": "mesh-image", "prompt": "x"}, 400, "needs an input image"},
	}
	for _, c := range cases {
		code, out := post(t, bridge.URL+c.path, c.body)
		if code != c.code || !strings.Contains(errMsg(out), c.want) {
			t.Errorf("%v: got %d %q, want %d containing %q", c.body, code, errMsg(out), c.code, c.want)
		}
	}
}

func TestComfy_MeshFromImage(t *testing.T) {
	f := &fakeComfy{mesh: true}
	bridge, _ := setup(t, f, map[string]string{"mesh-image": meshTemplate})
	img := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("png"))
	code, out := post(t, bridge.URL+"/v1/meshes/generations", map[string]any{"model": "mesh-image", "image": img, "seed": 5})
	if code != 200 {
		t.Fatalf("code %d %v", code, out)
	}
	d := out["data"].([]any)
	if len(d) != 1 {
		t.Fatalf("want 1 mesh, got %v", d)
	}
	m := d[0].(map[string]any)
	if m["mime_type"] != "model/gltf-binary" || m["filename"] != "p1.glb" {
		t.Fatalf("mesh = %v", m)
	}
	if p, _ := base64.StdEncoding.DecodeString(m["preview_b64"].(string)); string(p) != "bytes-of-p1.png" {
		t.Fatalf("preview = %q", p)
	}
	if len(f.uploads) != 1 || !strings.HasPrefix(f.uploads[0], "argos-") {
		t.Fatalf("uploads = %v", f.uploads)
	}
	if got := f.queued[0]["1"].(map[string]any)["inputs"].(map[string]any)["image"]; got != f.uploads[0] {
		t.Fatalf("LoadImage got %v, uploaded %v", got, f.uploads[0])
	}
}

func TestComfy_EditsUploadTheImage(t *testing.T) {
	edit := strings.Replace(pixelTemplate, `"{{style}}, {{prompt}}"`, `"{{prompt}}"`, 1)
	edit = strings.Replace(edit, `"8": {"class_type": "PreviewImage"`, `"1": {"class_type": "LoadImage", "inputs": {"image": "{{image}}"}}, "8": {"class_type": "PreviewImage"`, 1)
	f := &fakeComfy{}
	bridge, _ := setup(t, f, map[string]string{"img-edit": edit})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("model", "img-edit")
	mw.WriteField("prompt", "make it pixel art")
	fw, _ := mw.CreateFormFile("image", "me.png")
	fw.Write([]byte("png"))
	mw.Close()
	resp, err := http.Post(bridge.URL+"/v1/images/edits", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("code %d %s", resp.StatusCode, b)
	}
	if len(f.uploads) != 1 {
		t.Fatal("image not uploaded")
	}
}

func TestComfy_ErrorsAreReadable(t *testing.T) {
	f := &fakeComfy{refuse: true}
	bridge, _ := setup(t, f, map[string]string{"img-pixel": pixelTemplate})
	code, out := post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x"})
	if code != 422 || !strings.Contains(errMsg(out), "node 4 (CheckpointLoaderSimple): Value not in list: ckpt_name") {
		t.Fatalf("validation: %d %q", code, errMsg(out))
	}
	f.refuse, f.fail = false, "HIP out of memory"
	code, out = post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x"})
	if code != 422 || !strings.Contains(errMsg(out), "node 6 (TripoSGImageToMeshROCm): HIP out of memory") {
		t.Fatalf("execution: %d %q", code, errMsg(out))
	}
}

func TestComfy_TimeoutCancelsTheJob(t *testing.T) {
	f := &fakeComfy{hold: true}
	bridge, s := setup(t, f, map[string]string{"img-pixel": pixelTemplate})
	s.Timeout = 50 * time.Millisecond
	code, out := post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "img-pixel", "prompt": "x"})
	if code != 504 || !strings.Contains(errMsg(out), "--timeout") {
		t.Fatalf("got %d %q", code, errMsg(out))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancels != 1 {
		t.Fatalf("job not cancelled (%d)", f.cancels)
	}
}

func TestComfy_SingleTemplateIgnoresModelName(t *testing.T) {
	f := &fakeComfy{}
	bridge, s := setup(t, f, map[string]string{"img-pixel": pixelTemplate})
	s.Single = s.Templates["img-pixel"]
	code, _ := post(t, bridge.URL+"/v1/images/generations", map[string]any{"model": "whatever-argos-calls-it", "prompt": "x"})
	if code != 200 {
		t.Fatalf("code %d", code)
	}
}

func TestComfy_FreeHealthAndMissingNodes(t *testing.T) {
	f := &fakeComfy{}
	bridge, s := setup(t, f, map[string]string{"img-pixel": pixelTemplate, "mesh-image": meshTemplate})
	resp, _ := http.Get(bridge.URL + "/health")
	if resp.StatusCode != 200 {
		t.Fatalf("health %d", resp.StatusCode)
	}
	if err := s.Client.Free(t.Context()); err != nil || f.freed != 1 {
		t.Fatalf("free: %v %d", err, f.freed)
	}
	have, err := s.Client.NodeTypes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	miss := s.Templates["mesh-image"].Missing(have)
	if strings.Join(miss, ",") != "LoadImage,SaveGLB,TripoSGImageToMeshROCm" {
		t.Fatalf("missing = %v", miss)
	}
	down := NewClient("http://127.0.0.1:1")
	if err := down.Health(t.Context()); err == nil || !strings.Contains(err.Error(), "isn't answering") {
		t.Fatalf("health of a stopped ComfyUI: %v", err)
	}
}

// The shipped templates must all load: a typo in one would only show when
// Wizard first asks for that model.
func TestComfy_ShippedTemplatesLoad(t *testing.T) {
	ts, err := LoadDir("../../docker/comfyui/workflows")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"img-pixel", "img-pixel-photo", "img-sdxl", "mesh-image", "mesh-dnd", "mesh-dnd-gray"} {
		tp, ok := ts[name]
		if !ok {
			t.Errorf("%s.json missing", name)
			continue
		}
		wantKind := KindMesh
		if strings.HasPrefix(name, "img-") {
			wantKind = KindImage
		}
		if tp.Kind != wantKind {
			t.Errorf("%s kind %s", name, tp.Kind)
		}
		if _, err := tp.Fill(map[string]any{"prompt": "p", "negative": "", "seed": int64(1), "width": 1024, "height": 1024, "image": "x.png"}); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestComfy_ChoicesFromObjectInfo(t *testing.T) {
	tp, err := ParseTemplate([]byte(`{"defaults":{"checkpoint":"a.safetensors","size":"512"},"workflow":{
	 "4":{"class_type":"CheckpointLoaderSimple","inputs":{"ckpt_name":"{{checkpoint}}"}},
	 "5":{"class_type":"Paint","inputs":{"view_resolution":"{{size}}","note":"x {{prompt}}"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var info ObjectInfo
	json.Unmarshal([]byte(`{
	 "CheckpointLoaderSimple":{"input":{"required":{"ckpt_name":[["a.safetensors","b.safetensors"]]}}},
	 "Paint":{"input":{"optional":{"view_resolution":["COMBO",{"options":["512","768"]}]}}}}`), &info)
	ch := tp.Choices(info)
	if strings.Join(ch["checkpoint"], ",") != "a.safetensors,b.safetensors" || strings.Join(ch["size"], ",") != "512,768" {
		t.Fatalf("choices = %v", ch)
	}
	if _, ok := ch["prompt"]; ok {
		t.Fatal("a placeholder inside text is not a combo")
	}
}
