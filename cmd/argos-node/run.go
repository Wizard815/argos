package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
)

// run is what Argos starts in place of llama-server when the pool puts a
// model on a node. It asks the node to start llama-server with the same
// flags, prints the node's llama-server output (Argos reads it for slots and
// prompt progress), and serves 127.0.0.1:<port> here, forwarding each request
// to the node, so Argos's usual proxy (http://localhost:${PORT}) works as for
// a local model. When Argos stops it, the node stops llama-server.
//
// The node comes from ARGOS_NODE and ARGOS_NODE_URL, set by Argos at launch,
// and the GPUs from HIP_VISIBLE_DEVICES as that node numbers them.
func run(argv []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()
	return runCtx(ctx, argv, os.Stdout)
}

func runCtx(ctx context.Context, argv []string, stdout io.Writer) int {
	if len(argv) > 0 && argv[0] == "--" {
		argv = argv[1:]
	}
	node, base := os.Getenv("ARGOS_NODE"), strings.TrimRight(os.Getenv("ARGOS_NODE_URL"), "/")
	token := os.Getenv(nodes.TokenEnv)
	switch {
	case node == "" || base == "":
		fmt.Fprintf(os.Stderr, "argos-node run: node %q is not connected to Argos right now (no ARGOS_NODE_URL)\n", node)
		return 2
	case token == "":
		fmt.Fprintf(os.Stderr, "argos-node run: %s is not set on Argos\n", nodes.TokenEnv)
		return 2
	}
	flags := llamaFlags(argv)
	port := portOf(flags)
	if port == 0 {
		fmt.Fprintln(os.Stderr, "argos-node run: no --port <n> in the llama-server command")
		return 2
	}

	// Listen first, so Argos's health check finds the port as soon as the
	// node's llama-server answers.
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		fmt.Fprintf(os.Stderr, "argos-node run: port %d here: %v\n", port, err)
		return 1
	}
	target, err := url.Parse(base + "/node/proxy/" + strconv.Itoa(port) + "/")
	if err != nil {
		fmt.Fprintf(os.Stderr, "argos-node run: node url %q: %v\n", base, err)
		return 2
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.Header.Set("X-Argos-Node-Token", token)
		},
		FlushInterval: -1,
	}
	srv := &http.Server{Handler: proxy, ReadHeaderTimeout: 30 * time.Second}
	go srv.Serve(ln)
	defer srv.Close()

	env := map[string]string{}
	for _, kv := range os.Environ() {
		k, v, _ := strings.Cut(kv, "=")
		if passEnv.MatchString(k) {
			env[k] = v
		}
	}
	body, _ := json.Marshal(runRequest{Model: os.Getenv("ARGOS_NODE_MODEL"), Args: flags, Env: env})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/node/run", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Argos-Node-Token", token)
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return 0
		}
		fmt.Fprintf(os.Stderr, "argos-node run: cannot reach node %s at %s: %v\n", node, base, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		fmt.Fprintf(os.Stderr, "argos-node run: node %s refused: %s\n", node, strings.TrimSpace(string(msg)))
		return 1
	}
	fmt.Fprintf(os.Stderr, "argos-node run: running on node %s (GPU %s)\n", node, env["HIP_VISIBLE_DEVICES"])
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	exited := false
	for sc.Scan() {
		exited = exited || strings.HasPrefix(sc.Text(), exitedLine)
		stdout.Write(append(sc.Bytes(), '\n'))
	}
	if ctx.Err() != nil {
		return 0 // Argos stopped it
	}
	if !exited {
		// The node never said llama-server exited: the node itself stopped or
		// the network dropped. Argos does not count this as the model crashing
		// (router/crash.go), so the model can start on another machine.
		fmt.Fprintf(os.Stderr, "argos-node run: lost node %s: it stopped answering while the model ran\n", node)
		return 1
	}
	fmt.Fprintf(os.Stderr, "argos-node run: the model on node %s stopped\n", node)
	return 1
}

// exitedLine starts the node's last line when its llama-server exits.
const exitedLine = "argos-node: llama-server exited:"

// llamaFlags drops the program and any launcher words in front of the first
// flag: "llama-server -m x" and "/app/bin/remote-llama rocm -m x" both run as
// "-m x" with the node's own llama-server.
func llamaFlags(argv []string) []string {
	for i, a := range argv {
		if strings.HasPrefix(a, "-") {
			return argv[i:]
		}
	}
	return nil
}

var portFlag = regexp.MustCompile(`^--port=(\d+)$`)

func portOf(flags []string) int {
	for i, f := range flags {
		if (f == "--port" || f == "-p") && i+1 < len(flags) {
			n, _ := strconv.Atoi(flags[i+1])
			return n
		}
		if m := portFlag.FindStringSubmatch(f); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n
		}
	}
	return 0
}
