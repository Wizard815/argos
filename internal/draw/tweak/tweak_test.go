package tweak

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wizard815/Argos/internal/draw/space"
)

func TestTweak_ParseClampsAndDropsUnknown(t *testing.T) {
	r, err := Parse("Sure!\n```json\n{\"changes\":{\"top_scale\":9,\"rm_rf\":1,\"lowpoly\":\"x\",\"hue\":0.5},\"why\":\"bigger head\"}\n```")
	if err != nil {
		t.Fatal(err)
	}
	if r.Changes["top_scale"] != 1.5 || r.Changes["hue"] != 0.5 || len(r.Changes) != 2 {
		t.Errorf("changes %v", r.Changes)
	}
	if _, err := Parse(`{"changes":{}}`); err == nil {
		t.Error("empty change list should be an error")
	}
	if _, err := Parse("no json here"); err == nil {
		t.Error("expected error")
	}
}

func TestTweak_AskSendsSettingsAndPriority(t *testing.T) {
	var gotPrio, gotAuth string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPrio, gotAuth = r.Header.Get("X-Argos-Priority"), r.Header.Get("Authorization")
		json.NewDecoder(r.Body).Decode(&body)
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"content": `{"changes":{"lowpoly":0.8},"why":"chunkier"}`}}}})
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/v1", Model: "drawtoasset-tweak", Key: "k"}
	r, err := c.Ask(context.Background(), "chunkier please", space.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	if r.Changes["lowpoly"] != 0.8 || gotPrio != "low" || gotAuth != "Bearer k" {
		t.Errorf("%v %q %q", r.Changes, gotPrio, gotAuth)
	}
	msgs, _ := json.Marshal(body["messages"])
	if !strings.Contains(string(msgs), "top_scale") || !strings.Contains(string(msgs), "chunkier please") {
		t.Errorf("prompt missing settings or request")
	}
}

func TestTweak_DisabledWithoutConfig(t *testing.T) {
	var c *Client
	if c.Enabled() {
		t.Fatal("nil client enabled")
	}
	if _, err := (&Client{}).Ask(context.Background(), "x", nil); err == nil {
		t.Fatal("expected error")
	}
}

func TestTweak_FollowsAssistantModel(t *testing.T) {
	for _, oldArgos := range []bool{false, true} {
		var models []string
		var statusAuth string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/assistant/status":
				statusAuth = r.Header.Get("Authorization")
				w.Write([]byte(`{"ok":true,"models":{"chat":{"model":"gemma-4-e4b","where":"engine"},"embed":{"model":"bge"}}}`))
			case "/v1/chat/completions":
				var b map[string]any
				json.NewDecoder(r.Body).Decode(&b)
				m, _ := b["model"].(string)
				models = append(models, m)
				if oldArgos && m == "assistant" {
					w.WriteHeader(http.StatusNotFound)
					w.Write([]byte(`{"error":{"message":"model assistant not found"}}`))
					return
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
					"content": `{"changes":{"lowpoly":0.5}}`}}}})
			default:
				http.NotFound(w, r)
			}
		}))
		for _, base := range []string{srv.URL, srv.URL + "/v1/"} {
			models = nil
			c := &Client{BaseURL: base, Model: FollowAssistant, Key: "k"}
			if _, err := c.Ask(context.Background(), "less smooth", space.Defaults()); err != nil {
				t.Fatal(oldArgos, base, err)
			}
			want := "[assistant]"
			if oldArgos {
				want = "[assistant gemma-4-e4b]"
				if statusAuth != "Bearer k" {
					t.Errorf("status call without key: %q", statusAuth)
				}
			}
			if got := fmt.Sprint(models); got != want {
				t.Errorf("old=%v %s: models %s, want %s", oldArgos, base, got, want)
			}
		}
		srv.Close()
	}
}

func TestTweak_AssistantElsewhereExplains(t *testing.T) {
	for body, want := range map[string]string{
		`{"models":{"chat":{"model":"","where":"engine"}}}`:              "Settings -> Assistant",
		`{"models":{"chat":{"model":"qwen","where":"http://other/v1"}}}`: "DTA_ARGOS_MODEL",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
		_, err := (&Client{BaseURL: srv.URL}).ModelName(context.Background())
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", body, err)
		}
	}
}
