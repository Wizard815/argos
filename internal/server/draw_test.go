package server

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Wizard815/Argos/internal/draw/web"
)

func TestDraw_PanelAnswersUnderApiDraw(t *testing.T) {
	t.Setenv("ARGOS_DRAW_DIR", t.TempDir())
	t.Setenv("ARGOS_BLENDER", "/opt/test/blender")
	s, _, _, _ := imagesServer(t)
	code, me := doJSON(t, s, http.MethodGet, "/api/draw/me", nil)
	if code != 200 || me["blender"] != true || me["blender_path"] != "/opt/test/blender" || me["keep"] != true {
		t.Fatalf("me %d %v", code, me)
	}
	if code, _ := doJSON(t, s, http.MethodGet, "/api/draw/projects/../../etc", nil); code == 200 {
		t.Fatal("paths outside the panel must not answer")
	}
}

func TestDraw_KeepMarksBlenderAndSteamSafe(t *testing.T) {
	s, _, _, _ := imagesServer(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "front.png"), []byte("\x89PNG front"), 0o644)
	os.WriteFile(filepath.Join(dir, "model.glb"), []byte("glTF model"), 0o644)
	id, err := s.drawKeep(context.Background(), web.KeepRequest{As: "mesh", Title: "Goblin #v1", Ref: "p1/v1", Dir: dir, Rigged: true,
		Params: map[string]float64{"thickness": 0.4}})
	if err != nil || id == "" {
		t.Fatal(id, err)
	}
	pic, err := s.drawKeep(context.Background(), web.KeepRequest{As: "picture", Title: "Goblin #v1", Ref: "p1/v1", Dir: dir})
	if err != nil || pic == "" || pic == id {
		t.Fatal(pic, err)
	}
	// an AI result next to them
	png := "data:image/png;base64,iVBORw0KGgoAAAAAAAAAAAAAAAAAAAAA"
	_, up := doJSON(t, s, http.MethodPost, "/api/images/upload", map[string]any{"image": png, "made_by": "blender"})
	if up["made_by"] != "you" {
		t.Errorf("a caller can't say blender: %v", up)
	}
	doJSON(t, s, http.MethodPost, "/api/images/generate", map[string]any{"model": "mesh-image", "source": pic})

	_, all := doJSON(t, s, http.MethodGet, "/api/images?limit=50", nil)
	by := map[string]map[string]any{}
	for _, e := range all["entries"].([]any) {
		m := e.(map[string]any)
		by[m["id"].(string)] = m
	}
	if m := by[id]; m["made_by"] != "blender" || m["kind"] != "mesh" || m["rigged"] != true || m["preview"] == "" || m["ref"] != "p1/v1" {
		t.Errorf("kept mesh %v", m)
	}
	if by[pic]["made_by"] != "blender" || by[pic]["kind"] != "image" {
		t.Errorf("kept picture %v", by[pic])
	}
	ai := 0
	for _, m := range by {
		if m["source"] == pic {
			ai++
			if m["made_by"] != "ai" {
				t.Errorf("3D made from a Blender picture is still AI: %v", m)
			}
		}
	}
	if ai != 1 {
		t.Fatalf("want one AI result from the picture, got %d: %v", ai, by)
	}
	_, safe := doJSON(t, s, http.MethodGet, "/api/images?steam_safe=1", nil)
	for _, e := range safe["entries"].([]any) {
		if e.(map[string]any)["made_by"] == "ai" {
			t.Errorf("steam_safe listed an AI result: %v", e)
		}
	}
	if safe["total"].(float64) != 3 {
		t.Errorf("want mesh, picture and upload: %v", safe["total"])
	}
}
