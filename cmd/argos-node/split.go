package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
)

// split is what Argos runs on the main PC in place of llama-server when the
// pool splits a model across PCs. It asks each node in ARGOS_SPLIT for a
// ggml-rpc-server on the GPUs the pool chose, then runs the command here
// with --rpc pointing at them, printing everything (Argos reads it as the
// model's log). When the model stops, the nodes' servers stop; when a node
// goes away, the model is stopped, so Argos can load it again without it.
func split(argv []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return splitCtx(ctx, argv, os.Stdout, os.Stderr)
}

// splitPart mirrors server.SplitPart.
type splitPart struct {
	Node string `json:"node"`
	URL  string `json:"url"`
	GPUs string `json:"gpus"`
}

func splitCtx(ctx context.Context, argv []string, stdout, stderr io.Writer) int {
	if len(argv) > 0 && argv[0] == "--" {
		argv = argv[1:]
	}
	if len(argv) == 0 {
		fmt.Fprintln(stderr, "argos-node split: no command to run")
		return 2
	}
	var parts []splitPart
	if err := json.Unmarshal([]byte(os.Getenv("ARGOS_SPLIT")), &parts); err != nil || len(parts) == 0 {
		fmt.Fprintf(stderr, "argos-node split: ARGOS_SPLIT is not a list of nodes (%v)\n", err)
		return 2
	}
	token := os.Getenv(nodes.TokenEnv)
	if token == "" {
		fmt.Fprintf(stderr, "argos-node split: %s is not set on Argos\n", nodes.TokenEnv)
		return 2
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	lost := make(chan string, len(parts))
	var endpoints []string
	for _, p := range parts {
		if p.URL == "" {
			fmt.Fprintf(stderr, "argos-node split: lost node %s: it is not connected to Argos right now\n", p.Node)
			return 1
		}
		ep, err := borrow(ctx, p, token, stdout, lost)
		if err != nil {
			fmt.Fprintf(stderr, "argos-node split: cannot reach node %s: %v\n", p.Node, err)
			return 1
		}
		fmt.Fprintf(stderr, "argos-node split: node %s lends GPU %s through %s\n", p.Node, orAll(p.GPUs), ep)
		endpoints = append(endpoints, ep)
	}

	args := withRPC(argv, endpoints)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.Env = os.Environ()
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		fmt.Fprintf(stderr, "argos-node split: starting %s: %v\n", args[0], err)
		return 1
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	stopChild := func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(15 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			<-exited
		}
	}
	select {
	case err := <-exited:
		if err != nil {
			fmt.Fprintf(stderr, "argos-node split: llama-server exited: %v\n", err)
			return 1
		}
		return 0
	case <-ctx.Done():
		stopChild() // Argos stopped it
		return 0
	case node := <-lost:
		fmt.Fprintf(stderr, "argos-node split: lost node %s: its GPUs went away while the model ran\n", node)
		stopChild()
		return 1
	}
}

// borrow asks node p for a ggml-rpc-server and returns where it listens. The
// request stays open while the model runs (closing it stops the server); its
// output goes to out, and lost hears the node's name if it ends first.
func borrow(ctx context.Context, p splitPart, token string, out io.Writer, lost chan<- string) (string, error) {
	body, _ := json.Marshal(rpcRequest{Model: os.Getenv("ARGOS_NODE_MODEL"), GPUs: p.GPUs})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(p.URL, "/")+"/node/rpc", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Argos-Node-Token", token)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		resp.Body.Close()
		return "", fmt.Errorf("it refused: %s", strings.TrimSpace(string(msg)))
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	if !sc.Scan() || !strings.HasPrefix(sc.Text(), rpcLine) {
		resp.Body.Close()
		return "", fmt.Errorf("it did not say where its rpc server listens")
	}
	ep := strings.TrimSpace(strings.TrimPrefix(sc.Text(), rpcLine))
	go func() {
		defer resp.Body.Close()
		for sc.Scan() {
			fmt.Fprintf(out, "[%s rpc] %s\n", p.Node, sc.Text())
		}
		if ctx.Err() == nil {
			lost <- p.Node
		}
	}()
	return ep, nil
}

// withRPC adds the nodes' servers to the command's --rpc (keeping any it
// already names).
func withRPC(argv, endpoints []string) []string {
	out := make([]string, 0, len(argv)+2)
	extra := strings.Join(endpoints, ",")
	found := false
	for i := 0; i < len(argv); i++ {
		switch t := argv[i]; {
		case t == "--rpc" && i+1 < len(argv):
			out = append(out, t, argv[i+1]+","+extra)
			i++
			found = true
		case strings.HasPrefix(t, "--rpc="):
			out = append(out, t+","+extra)
			found = true
		default:
			out = append(out, t)
		}
	}
	if !found {
		out = append(out, "--rpc", extra)
	}
	return out
}
