package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
)

// A model too big for one PC can run as one copy over several: llama-server
// runs on the main Argos, and each node lends its GPUs through llama.cpp's
// ggml-rpc-server. Argos asks the node for one when it loads such a model
// (POST /node/rpc, from "argos-node split" on the main PC) and the node
// stops it when that request ends, as with /node/run.
//
// ggml-rpc-server has no login: anything that reaches its port can use the
// GPUs. So it runs only while a split model is loaded, and listens only on
// ARGOS_NODE_RPC_HOST (put the direct 10G link's address there).

// rpcLine starts the line that tells the main PC where the server listens.
const rpcLine = "argos-node: rpc endpoint:"

// rpcSettings reads the RPC settings: the server program, the address it
// listens on, and whether it caches weights.
func rpcSettings(s settings) (bin, host string, cache bool) {
	if strings.EqualFold(env("ARGOS_NODE_RPC", "on"), "off") {
		return "", "", false
	}
	bin = env("ARGOS_NODE_RPC_SERVER", "")
	if bin == "" {
		for _, name := range []string{"ggml-rpc-server", "rpc-server"} {
			if p, err := exec.LookPath(name); err == nil {
				bin = p
				break
			}
			if p := filepath.Join(filepath.Dir(s.llama), name); fileExists(p) {
				bin = p
				break
			}
		}
	} else if !fileExists(bin) {
		bin = ""
	}
	host = env("ARGOS_NODE_RPC_HOST", "")
	if host == "" {
		if u, err := url.Parse(s.advertise); err == nil {
			host = u.Hostname()
		}
	}
	cache = !strings.EqualFold(env("ARGOS_NODE_RPC_CACHE", "on"), "off")
	return bin, host, cache
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// rpcRequest is what the main PC sends to borrow this PC's GPUs.
type rpcRequest struct {
	Model string `json:"model"`
	GPUs  string `json:"gpus"` // as this PC numbers them; "" for all
}

var gpuList = regexp.MustCompile(`^[0-9]+(,[0-9]+)*$`)

// handleRPC starts ggml-rpc-server on the asked GPUs, says where it listens,
// then streams its output until the main PC hangs up.
func (a *agent) handleRPC(w http.ResponseWriter, r *http.Request) {
	if a.s.rpcBin == "" || a.s.rpcHost == "" {
		http.Error(w, "this node has no ggml-rpc-server (llama.cpp built with -DGGML_RPC=ON): set ARGOS_NODE_RPC_SERVER", http.StatusNotImplemented)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil {
		http.Error(w, "reading the rpc request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if req.GPUs != "" && !gpuList.MatchString(req.GPUs) {
		http.Error(w, "gpus must look like 0,1", http.StatusBadRequest)
		return
	}
	port, err := a.s.rpcPort, error(nil)
	if port == 0 {
		port, err = freePortOn(a.s.rpcHost)
	}
	if err != nil {
		http.Error(w, "no free port on "+a.s.rpcHost+" for ggml-rpc-server: "+err.Error(), http.StatusInternalServerError)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	args := []string{"-H", a.s.rpcHost, "-p", strconv.Itoa(port)}
	if a.s.rpcCache {
		args = append(args, "-c")
	}
	cmd := exec.CommandContext(ctx, a.s.rpcBin, args...)
	cmd.Env = os.Environ()
	if req.GPUs != "" {
		cmd.Env = append(cmd.Env, "HIP_VISIBLE_DEVICES="+req.GPUs, "CUDA_VISIBLE_DEVICES="+req.GPUs)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		http.Error(w, "starting "+a.s.rpcBin+": "+err.Error(), http.StatusInternalServerError)
		return
	}
	// read its output from the start: a pipe nobody reads stops the server
	// at its first line
	lines := make(chan string, 4096)
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			default: // nobody is reading fast enough: drop rather than block
			}
		}
		io.Copy(io.Discard, pr)
		close(lines)
	}()
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		pw.Close()
		done <- err
	}()
	adv := a.s.rpcAdv
	if adv == "" {
		adv = a.s.rpcHost
	}
	endpoint := net.JoinHostPort(adv, strconv.Itoa(port))
	dial := a.s.rpcHost
	if dial == "0.0.0.0" || dial == "::" {
		dial = "127.0.0.1"
	}
	if !waitListening(ctx, net.JoinHostPort(dial, strconv.Itoa(port)), 30*time.Second, done) {
		cancel()
		var tail []string
		for l := range lines {
			if tail = append(tail, l); len(tail) > 8 {
				tail = tail[1:]
			}
		}
		http.Error(w, "ggml-rpc-server did not start listening on "+endpoint+": "+strings.Join(tail, " | "), http.StatusInternalServerError)
		return
	}

	run := &nodeRun{Run: nodes.Run{Port: port, Model: req.Model + " (split, RPC)", GPUs: req.GPUs, Started: time.Now()}, cancel: cancel}
	a.mu.Lock()
	a.rpcs[port] = run
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.rpcs, port)
		a.mu.Unlock()
	}()
	log("rpc: %s borrows GPU %s through %s", req.Model, orAll(req.GPUs), endpoint)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	fmt.Fprintf(w, "%s %s\n", rpcLine, endpoint)
	if flusher != nil {
		flusher.Flush()
	}
	for l := range lines {
		if _, err := io.WriteString(w, l+"\n"); err != nil {
			cancel()
			break
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	for range lines {
	}
	err = <-done
	log("rpc: %s on %s ended: %v", req.Model, endpoint, err)
	if ctx.Err() == nil {
		fmt.Fprintf(w, "%s %v\n", exitedLine, err)
	}
}

func orAll(gpus string) string {
	if gpus == "" {
		return "all"
	}
	return gpus
}

// freePortOn asks the system for a free port on host.
func freePortOn(host string) (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// waitListening waits until addr takes connections, the process exits, or
// the time is up.
func waitListening(ctx context.Context, addr string, limit time.Duration, exited <-chan error) bool {
	end := time.Now().Add(limit)
	for time.Now().Before(end) {
		if c, err := net.DialTimeout("tcp", addr, time.Second); err == nil {
			c.Close()
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-exited:
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
	return false
}
