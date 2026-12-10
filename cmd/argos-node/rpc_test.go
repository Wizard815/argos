package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNode_SplitBorrowsTheNodesGPUsAndGivesThemBack(t *testing.T) {
	a, srv := testAgent(t)
	a.s.rpcBin, a.s.rpcHost, a.s.rpcCache = a.s.llama, "127.0.0.1", true
	assert.True(t, a.info().RPC, "the node says it can lend its GPUs")
	t.Setenv("FAKE_LLAMA", "1")
	t.Setenv(nodes.TokenEnv, "tok")
	t.Setenv("ARGOS_NODE_MODEL", "big--split")
	parts, _ := json.Marshal([]splitPart{{Node: "pc2", URL: srv.URL, GPUs: "0"}})
	t.Setenv("ARGOS_SPLIT", string(parts))
	port := freePort(t)

	ctx, cancel := context.WithCancel(context.Background())
	var out, errOut bytes.Buffer
	var mu sync.Mutex
	done := make(chan int, 1)
	go func() {
		done <- splitCtx(ctx, []string{"--", a.s.llama, "--host", "127.0.0.1", "--port", fmt.Sprint(port), "-m", "/models/big.gguf"},
			lockedWriter{&mu, &out}, lockedWriter{&mu, &errOut})
	}()

	var got map[string]string
	require.Eventually(t, func() bool {
		resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/info", port))
		if err != nil {
			return false
		}
		defer resp.Body.Close()
		return json.NewDecoder(resp.Body).Decode(&got) == nil
	}, 10*time.Second, 50*time.Millisecond)

	assert.True(t, strings.HasPrefix(got["rpc"], "127.0.0.1:"), "llama-server here gets the node's rpc server: %q", got["rpc"])
	require.Len(t, a.info().Runs, 1)
	assert.Equal(t, "big--split (split, RPC)", a.info().Runs[0].Model)
	assert.Equal(t, "0", a.info().Runs[0].GPUs)
	require.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return strings.Contains(out.String(), "[pc2 rpc] Starting RPC server") && strings.Contains(out.String(), "GPU 0, cache true")
	}, 5*time.Second, 50*time.Millisecond, "the node's rpc output reaches Argos")

	cancel()
	select {
	case code := <-done:
		assert.Equal(t, 0, code)
	case <-time.After(20 * time.Second):
		t.Fatal("split did not end")
	}
	require.Eventually(t, func() bool { return len(a.info().Runs) == 0 }, 20*time.Second, 50*time.Millisecond,
		"the node stops its rpc server when the model stops")
}

func TestNode_SplitWithoutRPCServerSaysSo(t *testing.T) {
	a, srv := testAgent(t)
	assert.False(t, a.info().RPC)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/node/rpc", strings.NewReader(`{"model":"m","gpus":"0"}`))
	req.Header.Set("X-Argos-Node-Token", "tok")
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusNotImplemented, resp.StatusCode)

	a.s.rpcBin, a.s.rpcHost = a.s.llama, "127.0.0.1"
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/node/rpc", strings.NewReader(`{"model":"m","gpus":"0;rm -rf"}`))
	req.Header.Set("X-Argos-Node-Token", "tok")
	resp, err = http.DefaultClient.Do(req)
	require.NoError(t, err)
	resp.Body.Close()
	assert.Equal(t, http.StatusBadRequest, resp.StatusCode, "gpus must be a plain list")
}

func TestNode_WithRPCAddsToTheCommand(t *testing.T) {
	assert.Equal(t, []string{"llama-server", "-m", "x", "--rpc", "a:1,b:2"}, withRPC([]string{"llama-server", "-m", "x"}, []string{"a:1", "b:2"}))
	assert.Equal(t, []string{"s", "--rpc", "c:3,a:1"}, withRPC([]string{"s", "--rpc", "c:3"}, []string{"a:1"}))
	assert.Equal(t, []string{"s", "--rpc=c:3,a:1"}, withRPC([]string{"s", "--rpc=c:3"}, []string{"a:1"}))
}
