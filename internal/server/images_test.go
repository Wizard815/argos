package server

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
)

const testPixel = `{"kind":"image","defaults":{"style":"pixel art"},"output_node":"9","workflow":{
 "6":{"class_type":"CLIPTextEncode","inputs":{"text":"{{style}}, {{prompt}}"}},
 "9":{"class_type":"SaveImage","inputs":{"images":["6",0]}}}}`

const testMesh = `{"kind":"mesh","defaults":{},"workflow":{
 "1":{"class_type":"LoadImage","inputs":{"image":"{{image}}"}},
 "9":{"class_type":"SaveGLB","inputs":{"mesh":["1",0],"filename_prefix":"3d/x"}}}}`

func imagesServer(t *testing.T) (*Server, *stubRouter, *[]map[string]any, string) {
	t.Helper()
	wfDir, galDir := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(wfDir, "img-pixel.json"), []byte(testPixel), 0o644)
	os.WriteFile(filepath.Join(wfDir, "mesh-image.json"), []byte(testMesh), 0o644)
	os.WriteFile(filepath.Join(wfDir, "not-routed.json"), []byte(testPixel), 0o644)
	cfg := config.Config{ImageGalleryDir: galDir, Models: map[string]config.ModelConfig{
		"comfyui": {Cmd: "argos-comfy serve --listen :${PORT} --comfy http://127.0.0.1:1 --workflows " + wfDir,
			Aliases: []string{"img-pixel", "mesh-image"}},
		"qwen": {Cmd: "llama-server -m x.gguf"},
	}}
	var calls []map[string]any
	local := newStubRouter([]string{"comfyui", "img-pixel", "mesh-image"}, "")
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var got map[string]any
		json.Unmarshal(body, &got)
		if got == nil {
			got = map[string]any{}
		}
		got["_path"] = r.URL.Path
		calls = append(calls, got)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/meshes/generations" {
			io.WriteString(w, `{"data":[{"b64_data":"`+base64.StdEncoding.EncodeToString([]byte("glTF"))+`","mime_type":"model/gltf-binary","seed":9,"preview_b64":"`+base64.StdEncoding.EncodeToString([]byte("prev"))+`"}]}`)
			return
		}
		io.WriteString(w, `{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString([]byte("png1"))+`","seed":5},{"b64_json":"`+base64.StdEncoding.EncodeToString([]byte("png2"))+`","seed":6}]}`)
	}
	return newTestServerWithConfig(cfg, local), local, &calls, galDir
}

func doJSON(t *testing.T, s *Server, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = strings.NewReader(string(b))
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestImages_WorkflowsListOnlyRoutableOnes(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	code, out := doJSON(t, s, http.MethodGet, "/api/images/workflows", nil)
	if code != 200 {
		t.Fatalf("code %d", code)
	}
	var ids []string
	for _, w := range out["workflows"].([]any) {
		ids = append(ids, w.(map[string]any)["id"].(string))
	}
	if strings.Join(ids, ",") != "img-pixel,mesh-image" {
		t.Fatalf("ids = %v", ids)
	}
	probs, _ := json.Marshal(out["problems"])
	if !strings.Contains(string(probs), "not-routed is not an alias") {
		t.Fatalf("problems = %s", probs)
	}
	mesh := out["workflows"].([]any)[1].(map[string]any)
	if mesh["needs_image"] != true || mesh["kind"] != "mesh" {
		t.Fatalf("mesh = %v", mesh)
	}
}

func TestImages_GenerateSavesRateListDelete(t *testing.T) {
	s, _, calls, galDir := imagesServer(t)
	code, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{
		"model": "img-pixel", "prompt": "a dwarf", "n": 2, "size": "512x512", "vars": map[string]any{"style": "16-bit"}})
	if code != 200 {
		t.Fatalf("code %d %v", code, out)
	}
	if (*calls)[0]["_path"] != "/v1/images/generations" || (*calls)[0]["n"] != float64(2) {
		t.Fatalf("call = %v", (*calls)[0])
	}
	entries := out["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries = %v", entries)
	}
	first := entries[0].(map[string]any)
	id := first["id"].(string)
	if first["seed"] != float64(5) || first["prompt"] != "a dwarf" || first["batch"] == "" {
		t.Fatalf("entry = %v", first)
	}
	if b, _ := os.ReadFile(filepath.Join(galDir, first["file"].(string))); string(b) != "png1" {
		t.Fatalf("file = %q", b)
	}

	code, out = doJSON(t, s, http.MethodPost, "/api/images/"+id, map[string]any{"stars": 4, "note": "nice beard"})
	if code != 200 || out["stars"] != float64(4) {
		t.Fatalf("rate %d %v", code, out)
	}
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/"+id, map[string]any{"stars": 9}); code != 400 {
		t.Fatalf("9 stars accepted: %d", code)
	}
	_, out = doJSON(t, s, http.MethodGet, "/api/images?min_stars=3", nil)
	if out["total"] != float64(1) {
		t.Fatalf("starred list = %v", out)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/images/"+id+"/file", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 || w.Body.String() != "png1" || w.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("file %d %q %s", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}

	if code, _ := doJSON(t, s, http.MethodDelete, "/api/images/"+id, nil); code != 200 {
		t.Fatalf("delete %d", code)
	}
	if _, err := os.Stat(filepath.Join(galDir, first["file"].(string))); !os.IsNotExist(err) {
		t.Fatal("file left behind")
	}
	_, out = doJSON(t, s, http.MethodGet, "/api/images", nil)
	if out["total"] != float64(1) {
		t.Fatalf("after delete = %v", out["total"])
	}
}

func TestImages_SendPictureTo3D(t *testing.T) {
	s, _, calls, _ := imagesServer(t)
	_, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "img-pixel", "prompt": "a dwarf"})
	src := out["entries"].([]any)[0].(map[string]any)["id"].(string)

	code, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh-image"})
	if code != 400 || !strings.Contains(out["error"].(string), "needs a picture") {
		t.Fatalf("no picture: %d %v", code, out)
	}
	code, out = doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh-image", "source": src})
	if code != 200 {
		t.Fatalf("code %d %v", code, out)
	}
	call := (*calls)[len(*calls)-1]
	if call["_path"] != "/v1/meshes/generations" {
		t.Fatalf("path %v", call["_path"])
	}
	if img, _ := base64.StdEncoding.DecodeString(call["image"].(string)); string(img) != "png1" {
		t.Fatalf("image sent = %q", img)
	}
	e := out["entries"].([]any)[0].(map[string]any)
	if e["mime"] != "model/gltf-binary" || !strings.HasSuffix(e["file"].(string), ".glb") || e["preview"] == "" || e["source"] != src {
		t.Fatalf("mesh entry = %v", e)
	}
}

func TestImages_PathsCannotLeaveTheGallery(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	for _, p := range []string{"/api/images/..%2F..%2Fetc%2Fpasswd/file", "/api/images/20261212-000000-zzzzzzzz/file", "/api/images/20261212-000000-0000abcd/secret"} {
		req := httptest.NewRequest(http.MethodGet, p, nil)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code == 200 {
			t.Errorf("%s served", p)
		}
	}
	code, _ := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh-image", "source": "../../x"})
	if code != 400 {
		t.Fatalf("bad source: %d", code)
	}
	code, _ = doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "qwen", "prompt": "x"})
	if code != 404 {
		t.Fatalf("a chat model is not an image workflow: %d", code)
	}
}

func TestImages_ErrorsPassThrough(t *testing.T) {
	s, local, _, _ := imagesServer(t)
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(422)
		io.WriteString(w, `{"error":{"message":"ComfyUI refused the workflow: node 4 (CheckpointLoaderSimple): Value not in list"}}`)
	}
	code, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "img-pixel", "prompt": "x"})
	if code != 422 || !strings.Contains(out["error"].(string), "Value not in list") {
		t.Fatalf("%d %v", code, out)
	}
}
