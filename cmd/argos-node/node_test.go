package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The test binary doubles as a fake llama-server: with FAKE_LLAMA=1 it
// serves /info on --host:--port, telling what it was started with.
func TestMain(m *testing.M) {
	if os.Getenv("FAKE_LLAMA") == "1" {
		if len(os.Args) > 1 && os.Args[1] == "-H" {
			fakeRPC(os.Args[1:])
			return
		}
		fakeLlama(os.Args[1:])
		return
	}
	os.Exit(m.Run())
}

func fakeLlama(args []string) {
	host, port, model, rpc := "", "", "", ""
	for i := 0; i+1 < len(args); i++ {
		switch args[i] {
		case "--rpc":
			rpc = args[i+1]
		case "--host":
			host = args[i+1]
		case "--port":
			port = args[i+1]
		case "-m":
			model = args[i+1]
		}
	}
	fmt.Println("fake llama-server listening on", host, port)
	http.HandleFunc("/info", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"host": host, "port": port, "model": model,
			"gpus": os.Getenv("HIP_VISIBLE_DEVICES"), "rpc": rpc, "token": r.Header.Get("X-Argos-Node-Token"), "path": r.URL.Path})
	})
	http.ListenAndServe(net.JoinHostPort(host, port), nil)
}

// fakeRPC stands in for ggml-rpc-server: it listens on -H:-p and says
// which GPUs it was given.
func fakeRPC(args []string) {
	host, port, cache := "", "", false
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-H":
			host = args[i+1]
		case "-p":
			port = args[i+1]
		case "-c":
			cache = true
		}
	}
	l, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		fmt.Println("fake rpc:", err)
		os.Exit(1)
	}
	fmt.Printf("Starting RPC server on %s:%s, GPU %s, cache %v\n", host, port, os.Getenv("HIP_VISIBLE_DEVICES"), cache)
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		c.Close()
	}
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func testAgent(t *testing.T) (*agent, *httptest.Server) {
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "qwen"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "qwen", "small.gguf"), []byte("gguf"), 0o644))
	a := newAgent(settings{token: "tok", name: "pc2", llama: os.Args[0], models: []string{dir}, advertise: "http://x", bind: "127.0.0.1"})
	a.gpus = func() []nodes.GPU { return []nodes.GPU{{ID: "0", Name: "MI50", TotalGiB: 16}} }
	srv := httptest.NewServer(a.handler())
	t.Cleanup(srv.Close)
	return a, srv
}

func TestNode_RunsAModelForArgosAndStopsIt(t *testing.T) {
	a, srv := testAgent(t)
	t.Setenv("FAKE_LLAMA", "1")
	t.Setenv("ARGOS_NODE", "pc2")
	t.Setenv("ARGOS_NODE_URL", srv.URL)
	t.Setenv("ARGOS_NODE_MODEL", "small")
	t.Setenv(nodes.TokenEnv, "tok")
	t.Setenv("HIP_VISIBLE_DEVICES", "0")
	port := freePort(t)
	// Argos and the node share this machine here, as Argos and a PC's own
	// llama.cpp can: the node's llama-server must not take Argos's port.

	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	var mu sync.Mutex
	done := make(chan int, 1)
	go func() {
		// Mode 3's launcher words in front are dropped; the node runs its own llama-server
		done <- runCtx(ctx, []string{"--", "/app/bin/remote-llama", "rocm", "--port", fmt.Sprint(port),
			"-m", "/app/models/qwen/small.gguf", "--host", "0.0.0.0"}, lockedWriter{&mu, &out})
	}()

	var got map[string]string
	require.Eventually(t, func() bool {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/info", port))
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return resp.StatusCode == 200 && json.NewDecoder(resp.Body).Decode(&got) == nil
	}, 10*time.Second, 50*time.Millisecond)

	assert.Equal(t, "127.0.0.1", got["host"], "llama-server only listens on the node itself")
	assert.NotEqual(t, fmt.Sprint(port), got["port"], "llama-server has a port of its own on the node")
	assert.Equal(t, filepath.Join(a.s.models[0], "qwen", "small.gguf"), got["model"], "found in the node's own folder")
	assert.Equal(t, "0", got["gpus"])
	assert.Empty(t, got["token"], "the node token is not passed on to llama-server")
	assert.Equal(t, "/info", got["path"])
	require.Len(t, a.info().Runs, 1)
	assert.Equal(t, "small", a.info().Runs[0].Model)
	mu.Lock()
	assert.Contains(t, out.String(), "fake llama-server listening", "its output reaches Argos")
	mu.Unlock()

	cancel()
	select {
	case code := <-done:
		assert.Equal(t, 0, code)
	case <-time.After(10 * time.Second):
		t.Fatal("run did not end")
	}
	require.Eventually(t, func() bool { return len(a.info().Runs) == 0 }, 20*time.Second, 50*time.Millisecond,
		"the node stops llama-server when Argos hangs up")
}

type lockedWriter struct {
	mu *sync.Mutex
	b  *bytes.Buffer
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func TestNode_RefusesAWrongToken(t *testing.T) {
	_, srv := testAgent(t)
	for _, path := range []string{"/node/info", "/node/proxy/5800/v1/models"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header.Set("X-Argos-Node-Token", "nope")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		assert.Equal(t, http.StatusUnauthorized, resp.StatusCode, path)
	}
	resp, err := http.Post(srv.URL+"/node/run", "application/json", strings.NewReader(`{"args":["--port","5800"]}`))
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusUnauthorized, resp.StatusCode)
}

func TestNode_ProxiesOnlyItsOwnRuns(t *testing.T) {
	_, srv := testAgent(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/node/proxy/22/", nil)
	req.Header.Set("X-Argos-Node-Token", "tok")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusNotFound, resp.StatusCode, "no reaching other ports on the node")
}

func TestNode_MissingModelFileSaysWhere(t *testing.T) {
	a, _ := testAgent(t)
	_, _, err := a.prepare(runRequest{Args: []string{"--port", "5800", "-m", "/app/models/nope.gguf"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nope.gguf is not in")
	assert.Contains(t, err.Error(), "pc2")
}

func TestNode_PrepareForcesLocalHost(t *testing.T) {
	a, _ := testAgent(t)
	args, port, err := a.prepare(runRequest{Args: []string{"--host=0.0.0.0", "--port=5801", "--model=/x/small.gguf", "-c", "4096"}})
	require.NoError(t, err)
	assert.Equal(t, 5801, port)
	assert.Equal(t, []string{"--port=5801", "--model=" + filepath.Join(a.s.models[0], "qwen", "small.gguf"), "-c", "4096", "--host", "127.0.0.1"}, args)
}

func TestNode_InfoListsFiles(t *testing.T) {
	a, _ := testAgent(t)
	info := a.info()
	assert.Equal(t, []nodes.File{{Path: "qwen/small.gguf", Bytes: 4}}, info.Files)
	assert.Equal(t, "pc2", info.Name)
}

func TestNode_WithPortReplacesEveryForm(t *testing.T) {
	assert.Equal(t, []string{"-m", "x", "--port", "7001"}, withPort([]string{"-m", "x", "--port", "10001"}, 7001))
	assert.Equal(t, []string{"--port=7001", "-c", "4"}, withPort([]string{"--port=10001", "-c", "4"}, 7001))
	assert.Equal(t, []string{"-p", "7001"}, withPort([]string{"-p", "10001"}, 7001))
}

func TestNode_LlamaFlagsDropLaunchers(t *testing.T) {
	assert.Equal(t, []string{"-m", "x"}, llamaFlags([]string{"llama-server", "-m", "x"}))
	assert.Equal(t, []string{"--port", "1"}, llamaFlags([]string{"/app/bin/docker-llama", "rocm", "--port", "1"}))
	assert.Equal(t, 5802, portOf([]string{"--port=5802"}))
}

// When the stream ends without the node saying llama-server exited, the node
// went away, and run says so in words Argos does not count as a crash.
func TestNode_RunTellsALostNodeFromACrash(t *testing.T) {
	for _, tc := range []struct {
		stream, want string
	}{
		{"model loaded\n", "lost node pc2"},
		{"model loaded\n" + exitedLine + " exit status 1\n", "the model on node pc2 stopped"},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, tc.stream) }))
		t.Setenv("ARGOS_NODE", "pc2")
		t.Setenv("ARGOS_NODE_URL", srv.URL)
		t.Setenv(nodes.TokenEnv, "tok")
		r, w, _ := os.Pipe()
		old := os.Stderr
		os.Stderr = w
		code := runCtx(context.Background(), []string{"--port", fmt.Sprint(freePort(t)), "-m", "x.gguf"}, io.Discard)
		os.Stderr = old
		w.Close()
		said, _ := io.ReadAll(r)
		srv.Close()
		assert.Equal(t, 1, code)
		assert.Contains(t, string(said), tc.want)
	}
}

func TestNode_PrepareFindsLoraListsAndKeepsScales(t *testing.T) {
	a, _ := testAgent(t)
	root := a.s.models[0]
	require.NoError(t, os.MkdirAll(filepath.Join(root, "loras"), 0o755))
	for _, f := range []string{"style.gguf", "pirate.gguf"} {
		require.NoError(t, os.WriteFile(filepath.Join(root, "loras", f), []byte("gguf"), 0o644))
	}
	args, _, err := a.prepare(runRequest{Args: []string{"--port", "5802", "-m", "/x/small.gguf",
		"--lora-scaled", "/app/models/loras/style.gguf:0.7,/app/models/loras/pirate.gguf:1.25", "--lora", "/y/pirate.gguf"}})
	require.NoError(t, err)
	l := filepath.Join(root, "loras")
	assert.Equal(t, []string{"--port", "5802", "-m", filepath.Join(root, "qwen", "small.gguf"),
		"--lora-scaled", filepath.Join(l, "style.gguf") + ":0.7," + filepath.Join(l, "pirate.gguf") + ":1.25",
		"--lora", filepath.Join(l, "pirate.gguf"), "--host", "127.0.0.1"}, args)
	_, _, err = a.prepare(runRequest{Args: []string{"--port", "5802", "-m", "/x/small.gguf", "--lora-scaled", "/app/models/gone.gguf:1"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "gone.gguf is not in")
}
