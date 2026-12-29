package server

import (
	"archive/zip"
	"bytes"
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
	local := newStubRouter([]string{"comfyui", "img-pixel", "mesh-image", "qwen"}, "")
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
		if r.URL.Path == "/v1/chat/completions" {
			io.WriteString(w, `{"choices":[{"message":{"content":"<think>hm</think>Sure:\n`+"```json\\n"+`{\"prompt\": \"old dwarf, blue cloak\", \"negative_prompt\": \"helmet\"}`+"\\n```"+`"}}]}`)
			return
		}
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

// A ComfyUI that doesn't answer is a status line, not a workflow problem.
func TestImages_ComfyDownIsAStatusNotAProblem(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	_, out := doJSON(t, s, http.MethodGet, "/api/images/workflows", nil)
	probs, _ := json.Marshal(out["problems"])
	if strings.Contains(string(probs), "isn't answering") {
		t.Fatalf("dial error in problems: %s", probs)
	}
	links := out["comfy"].([]any)
	if len(links) != 1 {
		t.Fatalf("comfy = %v", links)
	}
	l := links[0].(map[string]any)
	if l["up"] != false || l["url"] != "http://127.0.0.1:1" || l["model"] != "comfyui" || l["error"] == "" {
		t.Fatalf("link = %v", l)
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

func TestImages_LabelsComeFromTheTemplate(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	_, out := doJSON(t, s, http.MethodGet, "/api/images/workflows", nil)
	w := out["workflows"].([]any)[0].(map[string]any)
	if w["label"] != "img-pixel" {
		t.Fatalf("no label falls back to the id, got %v", w["label"])
	}
}

func TestImages_BulkRateDeleteAndZip(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	_, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "img-pixel", "prompt": "red soldier", "n": 2})
	var ids []string
	for _, e := range out["entries"].([]any) {
		ids = append(ids, e.(map[string]any)["id"].(string))
	}
	code, res := doJSON(t, s, http.MethodPost, "/api/images/bulk", map[string]any{"ids": ids, "action": "rate", "stars": 2})
	if code != 200 || res["done"] != float64(2) {
		t.Fatalf("rate %d %v", code, res)
	}
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/bulk", map[string]any{"ids": []string{"../x"}, "action": "delete"}); code != 400 {
		t.Fatalf("bad id should be refused, got %d", code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/images/zip?ids="+strings.Join(ids, ","), nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("zip %d %s", w.Code, w.Body)
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if len(names) != 4 || !strings.HasPrefix(names[0], "red-soldier-") {
		t.Fatalf("zip files = %v", names)
	}

	code, res = doJSON(t, s, http.MethodPost, "/api/images/bulk", map[string]any{"ids": ids, "action": "delete"})
	if code != 200 || res["done"] != float64(2) {
		t.Fatalf("delete %d %v", code, res)
	}
	_, list := doJSON(t, s, http.MethodGet, "/api/images", nil)
	if list["total"] != float64(0) {
		t.Fatalf("left = %v", list)
	}
}

func TestImages_CleanupSettings(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/settings", map[string]any{"cleanup_stars": 9}); code != 400 {
		t.Fatalf("9 stars should be refused, got %d", code)
	}
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/cleanup", map[string]any{}); code != 400 {
		t.Fatalf("clean-up while off should say so, got %d", code)
	}
	_, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "img-pixel", "prompt": "x", "n": 2})
	id := out["entries"].([]any)[0].(map[string]any)["id"].(string)
	doJSON(t, s, http.MethodPost, "/api/images/"+id, map[string]any{"stars": 1})
	code, res := doJSON(t, s, http.MethodPost, "/api/images/settings", map[string]any{"cleanup_stars": 2, "cleanup_days": 0})
	if code != 200 || res["would_prune"] != float64(1) {
		t.Fatalf("settings %d %v", code, res)
	}
	code, res = doJSON(t, s, http.MethodPost, "/api/images/cleanup", map[string]any{})
	if code != 200 || res["pruned"] != float64(1) {
		t.Fatalf("cleanup %d %v", code, res)
	}
	_, list := doJSON(t, s, http.MethodGet, "/api/images", nil)
	if list["total"] != float64(1) {
		t.Fatalf("the unrated one stays, the 1-star one goes: %v", list)
	}
}

func TestImages_RefineUsesTheChatModel(t *testing.T) {
	s, _, calls, _ := imagesServer(t)
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/refine", map[string]any{"model": "qwen", "prompt": "dwarf"}); code != 400 {
		t.Fatalf("no note should be refused, got %d", code)
	}
	code, out := doJSON(t, s, http.MethodPost, "/api/images/refine", map[string]any{"model": "qwen", "prompt": "dwarf", "note": "older, blue cloak, no helmet"})
	if code != 200 || out["prompt"] != "old dwarf, blue cloak" || out["negative_prompt"] != "helmet" {
		t.Fatalf("refine %d %v", code, out)
	}
	last := (*calls)[len(*calls)-1]
	msgs, _ := json.Marshal(last["messages"])
	if last["model"] != "qwen" || !strings.Contains(string(msgs), "blue cloak") {
		t.Fatalf("chat call = %v", last)
	}
}

func TestImages_UploadIsAnInputForGenerate(t *testing.T) {
	s, _, calls, _ := imagesServer(t)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...)
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/upload", map[string]any{"image": base64.StdEncoding.EncodeToString([]byte("hello"))}); code != 400 {
		t.Fatalf("not a picture should be refused, got %d", code)
	}
	code, up := doJSON(t, s, http.MethodPost, "/api/images/upload", map[string]any{"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png), "title": "my knight.png"})
	if code != 200 || up["model"] != "upload" || up["title"] != "my knight" {
		t.Fatalf("upload %d %v", code, up)
	}
	code, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh-image", "source": up["id"]})
	if code != 200 {
		t.Fatalf("generate %d %v", code, out)
	}
	if (*calls)[len(*calls)-1]["_path"] != "/v1/meshes/generations" {
		t.Fatalf("calls = %v", *calls)
	}
	if out["entries"].([]any)[0].(map[string]any)["title"] != "my knight" {
		t.Fatalf("mesh keeps the picture's name: %v", out)
	}
}

func TestImages_ParseRefine(t *testing.T) {
	if _, ok := parseRefine("no json here"); ok {
		t.Fatal("no JSON should fail")
	}
	if out, ok := parseRefine(`{"prompt": " a "}`); !ok || out.Prompt != "a" {
		t.Fatalf("got %v %v", out, ok)
	}
}

func TestImages_UploadFromAnAppCarriesToResults(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	png := "data:image/png;base64," + base64.StdEncoding.EncodeToString(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 16)...))
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/upload", map[string]any{"image": png, "from": "draw to asset"}); code != 400 {
		t.Fatalf("from must be an app name, got %d", code)
	}
	if code, _ := doJSON(t, s, http.MethodPost, "/api/images/upload", map[string]any{"image": png, "from": "drawtoasset", "ref": "a\nb"}); code != 400 {
		t.Fatalf("ref must be one line, got %d", code)
	}
	code, up := doJSON(t, s, http.MethodPost, "/api/images/upload", map[string]any{"image": png, "title": "goblin", "from": "drawtoasset", "ref": "goblins/v12"})
	if code != 200 || up["from"] != "drawtoasset" || up["ref"] != "goblins/v12" {
		t.Fatalf("upload %d %v", code, up)
	}
	code, out := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh-image", "source": up["id"]})
	if code != 200 {
		t.Fatalf("generate %d %v", code, out)
	}
	e := out["entries"].([]any)[0].(map[string]any)
	if e["from"] != "drawtoasset" || e["ref"] != "goblins/v12" || e["source"] != up["id"] {
		t.Fatalf("the mesh says where its picture came from: %v", e)
	}
}

// An sd-server model shows up as a picture kind, and the settings sd-server
// only reads from <sd_cpp_extra_args> go there.
func TestImages_SdcppModelIsAPictureKind(t *testing.T) {
	cfg := config.Config{ImageGalleryDir: t.TempDir(), Models: map[string]config.ModelConfig{
		"sakura": {Name: "Sakura (Ideogram)", Cmd: "ssh -p 2222 root@box /opt/sd/sd-server --diffusion-model /m/x.gguf --steps 12 --cfg-scale 1 --port ${PORT}"},
	}}
	var got map[string]any
	local := newStubRouter([]string{"sakura"}, "")
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/images/generations" {
			t.Errorf("path %s", r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, `{"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString([]byte("png"))+`"}]}`)
	}
	s := newTestServerWithConfig(cfg, local)
	_, out := doJSON(t, s, http.MethodGet, "/api/images/workflows", nil)
	wfs := out["workflows"].([]any)
	if len(wfs) != 1 {
		t.Fatalf("workflows = %v", wfs)
	}
	wf := wfs[0].(map[string]any)
	d := wf["defaults"].(map[string]any)
	if wf["engine"] != "sdcpp" || wf["kind"] != "image" || wf["label"] != "Sakura (Ideogram)" || d["steps"] != 12.0 || d["cfg"] != 1.0 {
		t.Fatalf("wf = %v", wf)
	}
	code, res := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "sakura",
		"prompt": "a fox <sd_cpp_extra_args>{\"seed\":1}</sd_cpp_extra_args>", "negative_prompt": "blurry", "seed": 7, "n": 1,
		"size": "1024x1024", "vars": map[string]any{"steps": 12, "cfg": "1"}})
	if code != 200 {
		t.Fatalf("code %d %v", code, res)
	}
	p := got["prompt"].(string)
	if strings.Count(p, "<sd_cpp_extra_args>") != 1 || !strings.HasPrefix(p, "a fox ") ||
		!strings.Contains(p, `"seed":7`) || !strings.Contains(p, `"negative_prompt":"blurry"`) ||
		!strings.Contains(p, `"sample_steps":12`) || !strings.Contains(p, `"txt_cfg":1`) {
		t.Fatalf("prompt = %s", p)
	}
	if _, ok := got["vars"]; ok || got["size"] != "1024x1024" || got["model"] != "sakura" {
		t.Fatalf("body = %v", got)
	}
	if len(res["entries"].([]any)) != 1 {
		t.Fatalf("entries = %v", res["entries"])
	}
}

// A LLaMA-Mesh model is a 3D kind; its OBJ answer is kept as a GLB with a
// preview, and an answer without a mesh is an error, not an empty result.
func TestImages_LlamaMeshMakesAGLB(t *testing.T) {
	cfg := config.Config{ImageGalleryDir: t.TempDir(), Models: map[string]config.ModelConfig{
		"mesh": {Cmd: "llama-server -m /models/LLaMA-Mesh-Q6_K.gguf --port ${PORT}"},
		"qwen": {Cmd: "llama-server -m qwen.gguf"},
	}}
	answer := "Sure.\nv 0 0 0\nv 10 0 0\nv 0 10 0\nv 0 0 10\nf 1 2 3\nf 1 2 4\nf 1 3 4\nf 2 3 4\n"
	var asked map[string]any
	local := newStubRouter([]string{"mesh", "qwen"}, "")
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&asked)
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": answer}}}})
		w.Write(b)
	}
	s := newTestServerWithConfig(cfg, local)
	_, out := doJSON(t, s, http.MethodGet, "/api/images/workflows", nil)
	wfs := out["workflows"].([]any)
	if len(wfs) != 1 || wfs[0].(map[string]any)["engine"] != "llamamesh" || wfs[0].(map[string]any)["kind"] != "mesh" {
		t.Fatalf("workflows = %v", wfs)
	}
	code, res := doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh", "prompt": "a stool", "n": 2, "seed": 3})
	if code != 200 {
		t.Fatalf("code %d %v", code, res)
	}
	msg := asked["messages"].([]any)[0].(map[string]any)["content"]
	if msg != "Create a 3D model of a stool" || asked["seed"] != 4.0 {
		t.Fatalf("asked = %v", asked)
	}
	entries := res["entries"].([]any)
	if len(entries) != 2 {
		t.Fatalf("entries = %v", entries)
	}
	e := entries[0].(map[string]any)
	if e["kind"] != "mesh" || e["mime"] != "model/gltf-binary" || e["preview"] == nil || e["made_by"] != "ai" {
		t.Fatalf("entry = %v", e)
	}
	answer = "I can't draw that."
	code, res = doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh", "prompt": "a cloud"})
	if code != http.StatusBadGateway || !strings.Contains(res["error"].(string), "no OBJ faces") {
		t.Fatalf("code %d %v", code, res)
	}
}

func TestImages_MeshWithoutAPreviewShowsItsSourcePicture(t *testing.T) {
	s, local, _, galDir := imagesServer(t)
	local.serveHTTP = func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"data":[{"b64_data":"`+base64.StdEncoding.EncodeToString([]byte("glTF"))+`","mime_type":"model/gltf-binary"}]}`)
	}
	png := []byte("\x89PNG\r\n\x1a\nsource")
	code, res := doJSON(t, s, http.MethodPost, "/api/images/generate",
		map[string]any{"model": "mesh-image", "image": base64.StdEncoding.EncodeToString(png)})
	if code != 200 {
		t.Fatalf("code %d %v", code, res)
	}
	name, _ := res["entries"].([]any)[0].(map[string]any)["preview"].(string)
	got, err := os.ReadFile(filepath.Join(galDir, name))
	if name == "" || err != nil || !bytes.Equal(got, png) {
		t.Fatalf("preview %q %v", name, err)
	}
}
