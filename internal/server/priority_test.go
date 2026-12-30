package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/router/scheduler"
	"github.com/Wizard815/Argos/internal/swaputil"
)

// An app's X-Argos-Priority reaches the scheduler's marks for that request:
// low is held (never makes a model unload), high is urged (sent past a model
// that is only staying loaded, not past one kept in use), and a request
// that asks for nothing is neither. The marks go when the request ends.
func TestProxy_PriorityHeaderMarksTheRequest(t *testing.T) {
	cases := []struct {
		name, priority, intent string
		held, forced           bool
	}{
		{"low", "low", "", true, false},
		{"high", "HIGH", "", false, true},
		{"none", "", "", false, false},
		{"batch intent is low", "", "batch", true, false},
		{"priority beats intent", "high", "batch", false, true},
		{"unknown", "urgent", "", false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tr := newInflightTracker()
			var id string
			var held, forced bool
			var note string
			h := CreateInflightMiddleware(tr, config.Config{})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				id = scheduler.RequestID(r.Context())
				held, forced = scheduler.Marks.Held(id), scheduler.Marks.Urged(id)
				if scheduler.Marks.Forced(id) {
					note = "forced"
				}
				for _, e := range tr.Current().Requests {
					if e.ID == id {
						note = e.Metadata["held"]
					}
				}
			}))
			ctx := swaputil.SetContext(context.Background(), swaputil.ReqContextData{ModelID: "coder", Metadata: map[string]string{}})
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil).WithContext(ctx)
			if c.priority != "" {
				req.Header.Set(swaputil.PriorityHeader, c.priority)
			}
			if c.intent != "" {
				req.Header.Set(swaputil.IntentHeader, c.intent)
			}
			h.ServeHTTP(httptest.NewRecorder(), req)
			if held != c.held || forced != c.forced {
				t.Fatalf("held=%v forced=%v, want held=%v forced=%v", held, forced, c.held, c.forced)
			}
			if note == "forced" {
				t.Fatal("only a person forces a request on")
			}
			if c.held && note == "" {
				t.Fatal("a low priority request says why it waits in the in-flight list")
			}
			if scheduler.Marks.Held(id) || scheduler.Marks.Urged(id) {
				t.Fatal("the marks outlive the request")
			}
		})
	}
}
