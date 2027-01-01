package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A model started again while its old llama-server is still stopping waits
// for it instead of failing with "port already used".
func TestAgent_RunWaitsForStoppingRun(t *testing.T) {
	a, srv := testAgent(t)
	sh := filepath.Join(t.TempDir(), "llama.sh")
	os.WriteFile(sh, []byte("#!/bin/bash\ntrap 'sleep 1; exit 0' TERM\necho up\nwhile true; do sleep 0.1; done\n"), 0o755)
	a.s.llama = sh
	post := func(ctx context.Context) int {
		r, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+"/node/run", strings.NewReader(`{"model":"small","args":["--port","9123","-m","/app/models/qwen/small.gguf"]}`))
		r.Header.Set("X-Argos-Node-Token", "tok")
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	ctx, cancel := context.WithCancel(context.Background())
	if c := post(ctx); c != 200 {
		t.Fatal(c)
	}
	time.Sleep(200 * time.Millisecond)
	if c := post(context.Background()); c != http.StatusConflict {
		t.Fatalf("a port in use: %d", c)
	}
	cancel()
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	if c := post(ctx2); c != 200 {
		t.Fatalf("start while the old one stops: %d", c)
	}
}
