package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
)

// rpc-server lends this machine's devices to a llama-server on another
// machine (the main Argos adds --rpc to a model's command). Unlike a model
// run, it is not started per request: it runs for as long as the node does,
// and llama.cpp only allocates on it while a model that uses it is loaded.

// rpcSpec is one rpc-server from ARGOS_NODE_RPC.
type rpcSpec struct {
	port   int
	device string // rpc-server -d, comma separated; "" for every device
}

var rpcDevice = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// parseRPC reads ARGOS_NODE_RPC: "50052", or "50052=ROCm0,50053=CUDA0",
// several devices on one server joined with "+" ("50052=ROCm0+ROCm1").
func parseRPC(v string) ([]rpcSpec, error) {
	var out []rpcSpec
	seen := map[int]bool{}
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		p, dev, _ := strings.Cut(part, "=")
		port, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("ARGOS_NODE_RPC: %q: start each entry with a port, e.g. 50052 or 50052=ROCm0", part)
		}
		if seen[port] {
			return nil, fmt.Errorf("ARGOS_NODE_RPC: port %d is listed twice", port)
		}
		seen[port] = true
		var devs []string
		for _, d := range strings.Split(dev, "+") {
			if d = strings.TrimSpace(d); d == "" {
				continue
			}
			if !rpcDevice.MatchString(d) {
				return nil, fmt.Errorf("ARGOS_NODE_RPC: %q is not a device name (ROCm0, CUDA0, CPU …)", d)
			}
			devs = append(devs, d)
		}
		out = append(out, rpcSpec{port: port, device: strings.Join(devs, ",")})
	}
	return out, nil
}

// findRPCServer is rpc-server's path: ggml-rpc-server (its current name),
// else the older rpc-server, on the PATH or in /app.
func findRPCServer() string {
	for _, name := range []string{"ggml-rpc-server", "rpc-server"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
		if _, err := os.Stat("/app/" + name); err == nil {
			return "/app/" + name
		}
	}
	return ""
}

// rpcProc is one supervised rpc-server.
type rpcProc struct {
	spec rpcSpec

	mu      sync.Mutex
	running bool
	problem string
}

func (p *rpcProc) set(running bool, problem string) {
	p.mu.Lock()
	p.running, p.problem = running, problem
	p.mu.Unlock()
}

func (p *rpcProc) status() nodes.RPCServer {
	p.mu.Lock()
	defer p.mu.Unlock()
	return nodes.RPCServer{Port: p.spec.port, Device: p.spec.device, Running: p.running, Problem: p.problem}
}

// rpcArgs is the rpc-server command line for one spec.
func (s settings) rpcArgs(spec rpcSpec) []string {
	args := []string{"-H", s.rpcHost, "-p", strconv.Itoa(spec.port)}
	if spec.device != "" {
		args = append(args, "-d", spec.device)
	}
	if s.rpcCache {
		args = append(args, "-c")
	}
	return args
}

// rpcStatus is what the heartbeat reports about the rpc-servers.
func (a *agent) rpcStatus() []nodes.RPCServer {
	if len(a.rpc) == 0 {
		return nil
	}
	out := make([]nodes.RPCServer, 0, len(a.rpc))
	for _, p := range a.rpc {
		out = append(out, p.status())
	}
	return out
}

// startRPC starts a supervisor for every rpc-server in ARGOS_NODE_RPC.
func (a *agent) startRPC(ctx context.Context) {
	for _, p := range a.rpc {
		go a.superviseRPC(ctx, p)
	}
}

// superviseRPC keeps one rpc-server running until ctx ends, restarting it
// after an exit: quickly the first time, then backing off to a minute while
// it keeps failing (a port in use, a missing device).
func (a *agent) superviseRPC(ctx context.Context, p *rpcProc) {
	backoff := 2 * time.Second
	for ctx.Err() == nil {
		if a.s.rpcServer == "" {
			p.set(false, "rpc-server not found: set ARGOS_NODE_RPC_SERVER (a llama.cpp built with -DGGML_RPC=ON)")
			log("rpc %d: %s", p.spec.port, p.status().Problem)
			return
		}
		args := a.s.rpcArgs(p.spec)
		cmd := exec.CommandContext(ctx, a.s.rpcServer, args...)
		cmd.Env = os.Environ()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
		cmd.WaitDelay = 10 * time.Second
		pr, pw := io.Pipe()
		cmd.Stdout, cmd.Stderr = pw, pw
		started := time.Now()
		if err := cmd.Start(); err != nil {
			pw.Close()
			p.set(false, err.Error())
			log("rpc %d: starting %s: %v", p.spec.port, a.s.rpcServer, err)
		} else {
			p.set(true, "")
			log("rpc %d: %s %s", p.spec.port, a.s.rpcServer, strings.Join(args, " "))
			go func() {
				sc := bufio.NewScanner(pr)
				for sc.Scan() {
					log("rpc %d: %s", p.spec.port, sc.Text())
				}
				io.Copy(io.Discard, pr)
			}()
			err := cmd.Wait()
			pw.Close()
			if ctx.Err() != nil {
				p.set(false, "")
				return
			}
			why := "exited"
			if err != nil {
				why = err.Error()
			}
			p.set(false, why)
			log("rpc %d: rpc-server %s; starting it again", p.spec.port, why)
		}
		if time.Since(started) > time.Minute {
			backoff = 2 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, time.Minute)
	}
}
