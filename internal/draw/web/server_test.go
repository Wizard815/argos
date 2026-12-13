package web

import (
	"bytes"
	"context"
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

	"github.com/Wizard815/Argos/internal/draw/blender"
	"github.com/Wizard815/Argos/internal/draw/store"
	"github.com/Wizard815/Argos/internal/draw/tweak"
)

// fakeRunner writes what Blender would, without Blender.
type fakeRunner struct {
	mu   sync.Mutex
	jobs []blender.Job
	fail map[string]bool
	gate chan struct{}
}

func (f *fakeRunner) Run(ctx context.Context, job blender.Job, progress func(int, int)) error {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	f.jobs = append(f.jobs, job)
	f.mu.Unlock()
	for i, v := range job.Variants {
		dir := filepath.Join(job.Out, v.ID)
		os.MkdirAll(dir, 0o755)
		info := map[string]any{"ok": !f.fail[v.ID], "bones": 12, "faces": 900}
		if f.fail[v.ID] {
			info["error"] = "outline too thin"
		}
		b, _ := json.Marshal(info)
		os.WriteFile(filepath.Join(dir, "info.json"), b, 0o644)
		for _, n := range []string{"front.png", "back.png", "model.glb", "model.blend"} {
			os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644)
		}
		if progress != nil {
			progress(i+1, len(job.Variants))
		}
	}
	return nil
}

var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")

type env struct {
	t   *testing.T
	srv *Server
	ts  *httptest.Server
	run *fakeRunner
	tok string
}

func newEnv(t *testing.T, token string, tw *tweak.Client) *env {
	return newEnvTweak(t, Config{MaxBatch: 50}, tw)
}

func newEnvCfg(t *testing.T, cfg Config) *env { return newEnvTweak(t, cfg, nil) }

func newEnvTweak(t *testing.T, cfg Config, tw *tweak.Client) *env {
	token := ""
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	run := &fakeRunner{fail: map[string]bool{}}
	srv := New(cfg, st, run, tw, nil)
	ctx, cancel := context.WithCancel(context.Background())
	srv.Start(ctx)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(func() { ts.Close(); cancel(); srv.Wait() })
	return &env{t: t, srv: srv, ts: ts, run: run, tok: token}
}

func (e *env) do(method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.ts.URL+path, rd)
	if e.tok != "" {
		req.Header.Set("Authorization", "Bearer "+e.tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	raw, _ := io.ReadAll(resp.Body)
	json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func (e *env) upload(name string, data []byte) (int, map[string]any) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.WriteField("name", name)
	fw, _ := mw.CreateFormFile("drawing", "d.png")
	fw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", e.ts.URL+"/projects", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if e.tok != "" {
		req.Header.Set("Authorization", "Bearer "+e.tok)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (e *env) waitBatch(pid string) map[string]any {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, p := e.do("GET", "/projects/"+pid, nil)
		bs := p["batches"].([]any)
		last := bs[len(bs)-1].(map[string]any)
		if s := last["status"]; s == "done" || s == "failed" {
			return p
		}
		time.Sleep(20 * time.Millisecond)
	}
	e.t.Fatal("batch never finished")
	return nil
}

func variants(p map[string]any) []map[string]any {
	var out []map[string]any
	for _, v := range p["variants"].([]any) {
		out = append(out, v.(map[string]any))
	}
	return out
}

func TestServer_UploadOnlyImages(t *testing.T) {
	e := newEnv(t, "", nil)
	if code, _ := e.upload("x", []byte("#!/bin/sh\nrm -rf /")); code != 400 {
		t.Errorf("script accepted: %d", code)
	}
	code, p := e.upload("Goblin", pngBytes)
	if code != 200 || p["name"] != "Goblin" {
		t.Errorf("png rejected: %d %v", code, p)
	}
}

func TestServer_BatchRateAndLearn(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("Goblin", pngBytes)
	pid := p["id"].(string)
	if code, out := e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 6, "wild": 1}); code != 200 {
		t.Fatalf("batch: %d %v", code, out)
	}
	p = e.waitBatch(pid)
	vs := variants(p)
	if len(vs) != 6 {
		t.Fatalf("got %d variants", len(vs))
	}
	for i, v := range vs {
		if v["status"] != "ok" {
			t.Fatalf("variant %v", v)
		}
		stars := 1
		if i < 2 {
			stars = 5
		}
		if code, _ := e.do("POST", "/projects/"+pid+"/variants/"+v["id"].(string)+"/stars", map[string]int{"stars": stars}); code != 200 {
			t.Fatalf("rate: %d", code)
		}
	}
	if code, _ := e.do("POST", "/projects/"+pid+"/variants/"+vs[0]["id"].(string)+"/stars", map[string]int{"stars": 9}); code != 400 {
		t.Errorf("9 stars accepted")
	}
	e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 6})
	p = e.waitBatch(pid)
	taste := 0
	for _, v := range variants(p)[6:] {
		if v["source"] == "taste" {
			taste++
		}
	}
	if taste == 0 {
		t.Errorf("second batch didn't use the ratings")
	}
	_, ts := e.do("GET", "/projects/"+pid+"/taste", nil)
	if ts["own"].(float64) != 6 || len(ts["effects"].([]any)) == 0 {
		t.Errorf("taste: %v", ts)
	}

	// a second drawing starts from the first one's ratings
	_, p2 := e.upload("Orc", pngBytes)
	_, ts2 := e.do("GET", "/projects/"+p2["id"].(string)+"/taste", nil)
	if ts2["other"].(float64) != 6 {
		t.Errorf("shared taste: %v", ts2)
	}
	e.do("PATCH", "/projects/"+p2["id"].(string), map[string]bool{"shared": false})
	_, ts3 := e.do("GET", "/projects/"+p2["id"].(string)+"/taste", nil)
	if ts3["other"].(float64) != 0 {
		t.Errorf("unshared still learns: %v", ts3)
	}
}

func TestServer_FailedVariantReported(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	e.run.gate = make(chan struct{})
	_, p = e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 2})
	vs := variants(p)
	e.run.fail[vs[0]["id"].(string)] = true
	if code, _ := e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 2}); code != 409 {
		t.Errorf("second batch while busy: %d", code)
	}
	close(e.run.gate)
	p = e.waitBatch(pid)
	vs = variants(p)
	if vs[0]["status"] != "failed" || vs[0]["error"] != "outline too thin" || vs[1]["status"] != "ok" {
		t.Errorf("statuses %v / %v", vs[0], vs[1])
	}
	if code, _ := e.do("POST", "/projects/"+pid+"/variants/"+vs[0]["id"].(string)+"/stars", map[string]int{"stars": 3}); code != 400 {
		t.Errorf("rating a failed model: %d", code)
	}
}

func TestServer_FilesStayInside(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	for _, path := range []string{
		"/files/" + pid + "/..%2f..%2fetc/passwd",
		"/files/" + pid + "/abc/project.json",
		"/files/" + pid + "/ABC/front.png",
		"/files/..%2f" + pid + "/abc/front.png",
	} {
		if code, _ := e.do("GET", path, nil); code == 200 {
			t.Errorf("%s served", path)
		}
	}
}

func TestServer_LocksApplyToBatches(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	if code, _ := e.do("PUT", "/projects/"+pid+"/locks", map[string]any{"locks": map[string]float64{"nope": 1}}); code != 400 {
		t.Errorf("unknown lock accepted")
	}
	e.do("PUT", "/projects/"+pid+"/locks", map[string]any{"locks": map[string]float64{"posterize": 4, "lowpoly": 7}})
	e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 5, "wild": 2})
	p = e.waitBatch(pid)
	for _, v := range variants(p) {
		ps := v["params"].(map[string]any)
		if ps["posterize"] != 4.0 || ps["lowpoly"] != 0.95 {
			t.Errorf("lock ignored: %v %v", ps["posterize"], ps["lowpoly"])
		}
	}
}

func TestServer_TweakBatch(t *testing.T) {
	argos := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"content": `{"changes":{"top_scale":1.45},"why":"bigger head"}`}}}})
	}))
	defer argos.Close()
	e := newEnv(t, "", &tweak.Client{BaseURL: argos.URL, Model: "m"})
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	code, out := e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 4, "tweak": "bigger head"})
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	vs := variants(out)
	if vs[0]["source"] != "tweak" || vs[0]["params"].(map[string]any)["top_scale"] != 1.45 {
		t.Errorf("first variant %v", vs[0])
	}
	if !strings.Contains(out["batches"].([]any)[0].(map[string]any)["note"].(string), "bigger head") {
		t.Errorf("note missing")
	}
	e.waitBatch(pid)
}

func TestServer_TweakWithoutModel(t *testing.T) {
	e := newEnv(t, "", &tweak.Client{})
	_, p := e.upload("x", pngBytes)
	code, out := e.do("POST", "/projects/"+p["id"].(string)+"/batches", map[string]any{"count": 2, "tweak": "x"})
	if code != 502 || !strings.Contains(out["error"].(string), "DTA_ARGOS_URL") {
		t.Errorf("%d %v", code, out)
	}
}

func TestServer_RestartMarksStaleBatches(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	p, _ := st.Create("x", ".png", pngBytes)
	st.Update(p.ID, func(p *store.Project) error {
		p.Batches = []store.Batch{{N: 1, Status: "running"}}
		p.Variants = []store.Variant{{ID: "abc", Batch: 1, Status: "pending"}}
		return nil
	})
	srv := New(Config{}, st, &fakeRunner{}, nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	srv.Start(ctx)
	cancel()
	srv.Wait()
	got, _ := st.Get(p.ID)
	if got.Batches[0].Status != "failed" || got.Variants[0].Status != "failed" {
		t.Errorf("stale batch kept: %+v %+v", got.Batches[0], got.Variants[0])
	}
}

func TestServer_BlendOnDemand(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 1})
	p = e.waitBatch(pid)
	vid := variants(p)[0]["id"].(string)
	os.Remove(filepath.Join(e.srv.store.VariantDir(pid, vid), "model.blend"))
	code, out := e.do("POST", "/projects/"+pid+"/variants/"+vid+"/blend", nil)
	if code != 200 || out["url"] != "/api/draw/files/"+pid+"/"+vid+"/model.blend" {
		t.Fatalf("%d %v", code, out)
	}
	if _, err := os.Stat(filepath.Join(e.srv.store.VariantDir(pid, vid), "model.blend")); err != nil {
		t.Error("blend not moved into place")
	}
	last := e.run.jobs[len(e.run.jobs)-1]
	if len(last.Exports) != 1 || last.Exports[0] != "blend" {
		t.Errorf("exports %v", last.Exports)
	}
}

func TestServer_HandSetBatch(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	if code, _ := e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 2, "params": map[string]float64{"bogus": 1}}); code != 400 {
		t.Errorf("unknown setting accepted: %d", code)
	}
	code, out := e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 4,
		"params": map[string]float64{"lowpoly": 0.6, "posterize": 99}})
	if code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	vs := variants(out)
	first := vs[0]["params"].(map[string]any)
	if vs[0]["source"] != "manual" || first["lowpoly"] != 0.6 || first["posterize"] != 8.0 || first["inflate"] != 0.9 {
		t.Errorf("first variant %v %v", vs[0]["source"], first)
	}
	if out["batches"].([]any)[0].(map[string]any)["note"] != "set by hand" {
		t.Errorf("note missing")
	}
	e.waitBatch(pid)
}

func TestServer_DeleteModelsKeepsTaste(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 3})
	p = e.waitBatch(pid)
	vs := variants(p)
	a, b := vs[0]["id"].(string), vs[1]["id"].(string)
	e.do("POST", "/projects/"+pid+"/variants/"+a+"/stars", map[string]int{"stars": 1})
	if code, _ := e.do("POST", "/projects/"+pid+"/variants/delete", map[string]any{"ids": []string{"../etc"}}); code != 400 {
		t.Errorf("bad id accepted: %d", code)
	}
	code, out := e.do("POST", "/projects/"+pid+"/variants/delete", map[string]any{"ids": []string{a, b, "nothere"}})
	if code != 200 || out["deleted"].(float64) != 2 {
		t.Fatalf("%d %v", code, out)
	}
	if _, err := os.Stat(e.srv.store.VariantDir(pid, a)); !os.IsNotExist(err) {
		t.Error("files still there")
	}
	if code, _ := e.do("GET", "/files/"+pid+"/"+a+"/front.png", nil); code != 404 {
		t.Errorf("deleted preview still served: %d", code)
	}
	_, ts := e.do("GET", "/projects/"+pid+"/taste", nil)
	if ts["own"].(float64) != 1 {
		t.Errorf("deleted model's stars should still count: %v", ts)
	}
	if code, _ := e.do("POST", "/projects/"+pid+"/variants/"+a+"/stars", map[string]int{"stars": 4}); code != 400 {
		t.Errorf("rated a deleted model: %d", code)
	}
	resp, _ := http.Get(e.ts.URL + "/projects")
	var list []map[string]any
	json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if list[0]["variants"].(float64) != 1 {
		t.Errorf("list counts deleted models: %v", list[0])
	}
}

func TestServer_DeleteWhileMakingRefused(t *testing.T) {
	e := newEnv(t, "", nil)
	_, p := e.upload("x", pngBytes)
	pid := p["id"].(string)
	e.run.gate = make(chan struct{})
	_, p = e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 1})
	id := variants(p)[0]["id"].(string)
	if code, _ := e.do("POST", "/projects/"+pid+"/variants/delete", map[string]any{"ids": []string{id}}); code != 400 {
		t.Errorf("deleted a model still being made: %d", code)
	}
	close(e.run.gate)
	e.waitBatch(pid)
}

func TestServer_KeepCopiesIntoTheGallery(t *testing.T) {
	var got []KeepRequest
	e := newEnvCfg(t, Config{MaxBatch: 50, Keep: func(ctx context.Context, k KeepRequest) (string, error) {
		got = append(got, k)
		return "g-1", nil
	}})
	if _, me := e.do("GET", "/me", nil); me["keep"] != true {
		t.Fatalf("me %v", me)
	}
	_, p := e.upload("Goblin", pngBytes)
	pid := p["id"].(string)
	_, out := e.do("POST", "/projects/"+pid+"/batches", map[string]any{"count": 2})
	vid := variants(out)[0]["id"].(string)
	e.waitBatch(pid)
	code, res := e.do("POST", "/projects/"+pid+"/variants/"+vid+"/keep", map[string]any{"as": "picture"})
	if code != 200 || res["id"] != "g-1" {
		t.Fatalf("%d %v", code, res)
	}
	if len(got) != 1 || got[0].As != "picture" || got[0].Ref != pid+"/"+vid || got[0].Title != "Goblin #"+vid || !got[0].Rigged {
		t.Errorf("keep %+v", got)
	}
	e.do("POST", "/projects/"+pid+"/variants/"+vid+"/keep", map[string]any{"as": "anything"})
	if got[1].As != "mesh" {
		t.Errorf("anything else keeps the mesh: %+v", got[1])
	}
	if code, _ := e.do("POST", "/projects/"+pid+"/variants/nope/keep", nil); code != 404 {
		t.Errorf("unknown model: %d", code)
	}
	off := newEnv(t, "", nil)
	_, p2 := off.upload("x", pngBytes)
	if code, _ := off.do("POST", "/projects/"+p2["id"].(string)+"/variants/abc/keep", nil); code != 409 {
		t.Errorf("without a gallery: %d", code)
	}
}

func TestServer_SaysWhenBlenderIsMissing(t *testing.T) {
	e := newEnvCfg(t, Config{MaxBatch: 50, Blender: func() string { return "" }})
	if _, me := e.do("GET", "/me", nil); me["blender"] != false {
		t.Fatalf("me %v", me)
	}
}
