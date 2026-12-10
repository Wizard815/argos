package server

import (
	"net"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
)

// RPC workers: ggml rpc-servers that lend a model extra devices on another
// machine (or a card this machine's llama.cpp cannot drive). The pool's
// rpc.models list says which models use which; when such a model starts on
// this machine, Argos adds --rpc with the workers that answer.

// rpcDialTimeout bounds the check that a worker is up.
const rpcDialTimeout = 1500 * time.Millisecond

// rpcDial checks that something listens at addr. A var for tests.
var rpcDial = func(addr string) error {
	c, err := net.DialTimeout("tcp", addr, rpcDialTimeout)
	if err != nil {
		return err
	}
	return c.Close()
}

// rpcAddress resolves a worker name: one from rpc.workers, or a node's
// rpc-server "<node>/<port>".
func (s *Server) rpcAddress(name string) (string, error) {
	if w, ok := s.cfg.Routing.Router.Settings.Pool.RPC.Workers[name]; ok {
		return w.Address, nil
	}
	return nodes.Default.RPCAddress(name)
}

// hasRPCFlag reports whether a command already names its rpc-servers.
func hasRPCFlag(argv []string) bool {
	for _, t := range argv {
		if t == "--rpc" || strings.HasPrefix(t, "--rpc=") {
			return true
		}
	}
	return false
}

// launchArgs adds --rpc for the workers a model uses, when it starts on
// this machine. A worker that is not up is left out with a warning, so the
// model still starts (on what is left) instead of failing to connect.
func (s *Server) launchArgs(modelID string, argv, env []string) []string {
	if s.cfg.Routing.Router.Use != "pool" {
		return nil
	}
	workers := s.cfg.Routing.Router.Settings.Pool.RPC.Models[modelID]
	if len(workers) == 0 {
		return nil
	}
	if node := envValue(env, process.NodeEnv); node != "" {
		s.proxylog.Infof("rpc: %s runs on node %s, so its rpc workers (%s) are not added", modelID, node, strings.Join(workers, ", "))
		return nil
	}
	if hasRPCFlag(argv) {
		s.proxylog.Infof("rpc: %s already has --rpc in its command; pool.rpc.models is not added", modelID)
		return nil
	}
	var addrs, used []string
	for _, w := range workers {
		addr, err := s.rpcAddress(w)
		if err == nil {
			err = rpcDial(addr)
		}
		if err != nil {
			s.proxylog.Warnf("rpc: %s starts without worker %s: %v", modelID, w, err)
			continue
		}
		if !slices.Contains(addrs, addr) {
			addrs = append(addrs, addr)
			used = append(used, w)
		}
	}
	if len(addrs) == 0 {
		s.proxylog.Warnf("rpc: none of %s's rpc workers answer; it starts on this machine's devices only", modelID)
		return nil
	}
	s.proxylog.Infof("rpc: %s also uses %s (--rpc %s)", modelID, strings.Join(used, ", "), strings.Join(addrs, ","))
	return append(slices.Clone(argv), "--rpc", strings.Join(addrs, ","))
}

// rpcWorkerView is one worker on Servers -> GPU nodes.
type rpcWorkerView struct {
	Name      string   `json:"name"`
	Address   string   `json:"address,omitempty"`
	Source    string   `json:"source"` // "config", or the node that runs it
	Device    string   `json:"device,omitempty"`
	GiB       float64  `json:"gib,omitempty"`
	Reachable bool     `json:"reachable"`
	Problem   string   `json:"problem,omitempty"`
	Models    []string `json:"models"`
}

// rpcProbeCache keeps the last reachability checks, so the GPU nodes page
// (which refreshes every 5 seconds) does not open a connection to every
// rpc-server each time.
type rpcProbeCache struct {
	mu   sync.Mutex
	seen map[string]rpcProbe
}

type rpcProbe struct {
	at  time.Time
	err error
}

const rpcProbeTTL = 15 * time.Second

var rpcProbes = &rpcProbeCache{seen: map[string]rpcProbe{}}

func (c *rpcProbeCache) check(addr string) error {
	c.mu.Lock()
	if p, ok := c.seen[addr]; ok && time.Since(p.at) < rpcProbeTTL {
		c.mu.Unlock()
		return p.err
	}
	c.mu.Unlock()
	err := rpcDial(addr)
	c.mu.Lock()
	c.seen[addr] = rpcProbe{at: time.Now(), err: err}
	c.mu.Unlock()
	return err
}

// rpcWorkers lists the configured workers and the ones nodes run, with
// whether each answers and which models use it.
func (s *Server) rpcWorkers(all []nodes.Node) []rpcWorkerView {
	rc := s.cfg.Routing.Router.Settings.Pool.RPC
	users := map[string][]string{}
	for model, ws := range rc.Models {
		for _, w := range ws {
			users[w] = append(users[w], model)
		}
	}
	var out []rpcWorkerView
	for name, w := range rc.Workers {
		out = append(out, rpcWorkerView{Name: name, Address: w.Address, Source: "config", GiB: w.GiB})
	}
	for _, n := range all {
		for _, rs := range n.RPC {
			out = append(out, rpcWorkerView{Name: nodes.RPCWorkerName(n.Name, rs.Port), Source: n.Name, Device: rs.Device})
		}
	}
	// a model may name a node worker that has not connected (yet)
	for w := range users {
		if !slices.ContainsFunc(out, func(v rpcWorkerView) bool { return v.Name == w }) {
			out = append(out, rpcWorkerView{Name: w, Source: strings.SplitN(w, "/", 2)[0]})
		}
	}
	var wg sync.WaitGroup
	for i := range out {
		v := &out[i]
		v.Models = users[v.Name]
		if v.Models == nil {
			v.Models = []string{}
		}
		sort.Strings(v.Models)
		wg.Add(1)
		go func() {
			defer wg.Done()
			addr, err := s.rpcAddress(v.Name)
			if err == nil {
				v.Address = addr
				err = rpcProbes.check(addr)
			}
			v.Reachable = err == nil
			if err != nil {
				v.Problem = err.Error()
			}
		}()
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
