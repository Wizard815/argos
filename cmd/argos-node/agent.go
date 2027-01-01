package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Wizard815/Argos/internal/gpumem"
	"github.com/Wizard815/Argos/internal/hw"
	"github.com/Wizard815/Argos/internal/nodes"
)

const heartbeatEvery = 5 * time.Second

// settings is the agent's configuration, from the environment.
type settings struct {
	argosURL  string
	token     string
	name      string
	advertise string
	listen    string
	llama     string
	models    []string
	reserve   float64
	bind      string   // where llama-server listens, 127.0.0.1
	pc        string   // the PC's name (ARGOS_NODE_PC), sent as the host; "" sends the host name
	gpuNames  []string // ARGOS_NODE_GPU_NAMES: names for cards the driver does not name

	// RPC: lending this PC's GPUs to a model split across PCs
	rpcBin   string // ggml-rpc-server; "" when not found or switched off
	rpcHost  string // the address it listens on (the fast link's IP)
	rpcAdv   string // the address the main PC dials, when it differs (Docker: listen 0.0.0.0)
	rpcPort  int    // a fixed port (Docker maps it); 0 picks a free one per split
	rpcCache bool   // -c: keep the weights it was sent, so the next load skips the network
}

var nameSafe = regexp.MustCompile(`[^a-z0-9_-]+`)

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func loadSettings() (settings, error) {
	host, _ := os.Hostname()
	name := strings.Trim(nameSafe.ReplaceAllString(strings.ToLower(host), "-"), "-")
	s := settings{
		argosURL:  strings.TrimRight(env("ARGOS_URL", ""), "/"),
		token:     env(nodes.TokenEnv, ""),
		name:      env("ARGOS_NODE_NAME", name),
		listen:    env("ARGOS_NODE_LISTEN", ":8089"),
		llama:     env("ARGOS_NODE_LLAMA_SERVER", ""),
		reserve:   1,
		advertise: strings.TrimRight(env("ARGOS_NODE_ADVERTISE", ""), "/"),
		bind:      "127.0.0.1",
		pc:        env("ARGOS_NODE_PC", ""),
	}
	for _, n := range strings.Split(env("ARGOS_NODE_GPU_NAMES", ""), ",") {
		s.gpuNames = append(s.gpuNames, strings.TrimSpace(n))
	}
	for _, d := range strings.Split(env("ARGOS_NODE_MODELS", "/models"), ",") {
		if d = strings.TrimSpace(d); d != "" {
			s.models = append(s.models, d)
		}
	}
	if v := env("ARGOS_NODE_RESERVE_GIB", ""); v != "" {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil || f < 0 {
			return s, fmt.Errorf("ARGOS_NODE_RESERVE_GIB=%q is not a number of GiB", v)
		}
		s.reserve = f
	}
	if s.llama == "" {
		if p, err := exec.LookPath("llama-server"); err == nil {
			s.llama = p
		} else {
			s.llama = "/app/llama-server"
		}
	}
	if s.advertise == "" {
		_, port, _ := net.SplitHostPort(s.listen)
		if ip := firstIP(); ip != "" && port != "" {
			s.advertise = "http://" + net.JoinHostPort(ip, port)
		}
	}
	s.rpcBin, s.rpcHost, s.rpcCache = rpcSettings(s)
	s.rpcAdv = env("ARGOS_NODE_RPC_ADVERTISE", s.rpcHost)
	if v := env("ARGOS_NODE_RPC_PORT", ""); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1024 || n > 65535 {
			return s, fmt.Errorf("ARGOS_NODE_RPC_PORT=%q is not a port from 1024 to 65535", v)
		}
		s.rpcPort = n
	}
	switch {
	case s.argosURL == "":
		return s, errors.New("ARGOS_URL is not set: the main Argos engine, e.g. http://192.168.20.5:8081")
	case s.token == "":
		return s, fmt.Errorf("%s is not set: use the same value as on the main Argos", nodes.TokenEnv)
	case !nodes.ValidName(s.name):
		return s, fmt.Errorf("ARGOS_NODE_NAME=%q: use lower case letters, digits, - and _ (and not %q)", s.name, nodes.Local)
	case s.advertise == "":
		return s, errors.New("ARGOS_NODE_ADVERTISE is not set and no LAN address was found: set it to http://<this PC's IP>:8089")
	}
	return s, nil
}

// firstIP is this machine's first non-loopback IPv4 address.
func firstIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok && !ipn.IP.IsLoopback() && ipn.IP.To4() != nil {
			return ipn.IP.String()
		}
	}
	return ""
}

// agent is the running node.
type agent struct {
	s settings

	names []string // GPU names, by index, read once

	mu    sync.Mutex
	runs  map[int]*nodeRun
	rpcs  map[int]*nodeRun // ggml-rpc-servers lent to split models, by port
	files []nodes.File
	paths map[string]string // relative path -> absolute, for the files
	scan  time.Time

	// gpus reads the cards; a var for tests
	gpus func() []nodes.GPU
}

type nodeRun struct {
	nodes.Run
	local  int // the port llama-server really listens on here (see handleRun)
	cancel context.CancelFunc
	ctx    context.Context // done once the run was told to stop
}

func newAgent(s settings) *agent {
	a := &agent{s: s, runs: map[int]*nodeRun{}, rpcs: map[int]*nodeRun{}, paths: map[string]string{}}
	a.gpus = a.readGPUs
	return a
}

// readGPUs reads every card's total and used VRAM.
func (a *agent) readGPUs() []nodes.GPU {
	cards, _ := gpumem.Detect()
	used := gpumem.Used()
	stats := cardStats()
	procs := cardProcs()
	out := make([]nodes.GPU, 0, len(cards))
	for i, c := range cards {
		st := stats[c.ID]
		g := nodes.GPU{ID: c.ID, TotalGiB: c.TotalGiB, UsedGiB: used[c.ID], TempC: st.temp, PowerW: st.power, BusyPct: st.busy,
			Procs: procs[c.ID]}
		if i < len(a.names) {
			g.Name = a.names[i]
		}
		if g.Name == "" && i < len(a.s.gpuNames) {
			g.Name = a.s.gpuNames[i] // the driver gave no model name (rocm-smi in a container)
		}
		out = append(out, g)
	}
	return out
}

func (a *agent) readNames() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	snap, err := hw.Detect(ctx, version)
	if err != nil {
		return
	}
	for _, acc := range snap.Accelerators {
		name := ""
		if acc.Model != nil {
			name = *acc.Model
		}
		a.names = append(a.names, name)
	}
}

// rescan lists the .gguf files in the model folders, at most once a minute.
func (a *agent) rescan(force bool) {
	a.mu.Lock()
	if !force && time.Since(a.scan) < time.Minute {
		a.mu.Unlock()
		return
	}
	a.scan = time.Now()
	a.mu.Unlock()

	var files []nodes.File
	paths := map[string]string{}
	for _, root := range a.s.models {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if p != root && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(strings.ToLower(d.Name()), ".gguf") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if _, dup := paths[rel]; dup {
				return nil
			}
			paths[rel] = p
			files = append(files, nodes.File{Path: rel, Bytes: info.Size()})
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	a.mu.Lock()
	a.files, a.paths = files, paths
	a.mu.Unlock()
}

func (a *agent) info() nodes.Info {
	a.rescan(false)
	host, _ := os.Hostname()
	if a.s.pc != "" {
		host = a.s.pc // the PC's own name: two nodes on one PC show as one PC (in a container, the host name is the container's)
	}
	info := nodes.Info{Name: a.s.name, URL: a.s.advertise, Version: version, Host: host,
		ReserveGiB: a.s.reserve, GPUs: a.gpus(), Backend: backend(), System: a.readSystem(),
		RPC: a.s.rpcBin != "" && a.s.rpcHost != ""}
	if _, err := os.Stat(a.s.llama); err != nil {
		info.Problem = "llama-server not found at " + a.s.llama + ": set ARGOS_NODE_LLAMA_SERVER"
	}
	a.mu.Lock()
	info.Files = append([]nodes.File(nil), a.files...)
	for _, r := range a.runs {
		info.Runs = append(info.Runs, r.Run)
	}
	for _, r := range a.rpcs {
		info.Runs = append(info.Runs, r.Run)
	}
	a.mu.Unlock()
	sort.Slice(info.Runs, func(i, j int) bool { return info.Runs[i].Port < info.Runs[j].Port })
	if len(info.GPUs) == 0 && info.Problem == "" {
		info.Problem = "no GPUs found (rocm-smi or /sys/class/drm): pass the GPUs into this container"
	}
	return info
}

// cudaGPUEnv mirrors Argos's GPU pick into CUDA_VISIBLE_DEVICES on an NVIDIA
// node (P4, T400). Argos always sends the pick as HIP_VISIBLE_DEVICES, which
// CUDA ignores, so without this a CUDA llama-server used every card.
func cudaGPUEnv(env map[string]string, be string) []string {
	if be != "cuda" {
		return nil
	}
	if _, set := env["CUDA_VISIBLE_DEVICES"]; set {
		return nil
	}
	if gpus, ok := env["HIP_VISIBLE_DEVICES"]; ok {
		return []string{"CUDA_VISIBLE_DEVICES=" + gpus}
	}
	return nil
}

func backend() string {
	if _, err := exec.LookPath("rocm-smi"); err == nil {
		return "rocm"
	}
	if _, err := exec.LookPath("nvidia-smi"); err == nil {
		return "cuda"
	}
	return ""
}

// ----- HTTP ------------------------------------------------------------------

func (a *agent) authorized(r *http.Request) bool {
	sent := r.Header.Get("X-Argos-Node-Token")
	if sent == "" {
		sent, _ = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	}
	reg := nodes.NewRegistry()
	reg.SetToken(a.s.token)
	return reg.CheckToken(strings.TrimSpace(sent))
}

func (a *agent) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok\n") })
	mux.HandleFunc("GET /node/info", a.guard(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(a.info())
	}))
	mux.HandleFunc("POST /node/run", a.guard(a.handleRun))
	mux.HandleFunc("POST /node/rpc", a.guard(a.handleRPC))
	mux.HandleFunc("/node/proxy/{port}/{rest...}", a.guard(a.handleProxy))
	return mux
}

func (a *agent) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.authorized(r) {
			http.Error(w, "wrong node token: "+nodes.TokenEnv+" must be the same on Argos and this node", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

// runRequest is what Argos sends to start a model.
type runRequest struct {
	Model string            `json:"model"`
	Args  []string          `json:"args"` // llama-server flags, without the program
	Env   map[string]string `json:"env"`
}

// passEnv is the environment a run may set: GPU choice and llama.cpp/ROCm
// tuning. Anything else from the request is dropped.
var passEnv = regexp.MustCompile(`^(HIP_VISIBLE_DEVICES|CUDA_VISIBLE_DEVICES|ROCR_VISIBLE_DEVICES|GPU_DEVICE_ORDINAL|HSA_[A-Z0-9_]+|LLAMA_[A-Z0-9_]+|GGML_[A-Z0-9_]+|ROCBLAS_[A-Z0-9_]+|HIPBLASLT_[A-Z0-9_]+|AMD_[A-Z0-9_]+)$`)

// fileFlags take a model file path.
var fileFlags = map[string]bool{"-m": true, "--model": true, "--mmproj": true, "-mm": true,
	"-md": true, "--model-draft": true, "--lora": true, "--lora-scaled": true, "--control-vector": true}

// prepare checks a run request and makes its arguments right for this
// machine: model files found in this node's folders, llama-server on
// 127.0.0.1 only. It returns the arguments and the port.
func (a *agent) prepare(req runRequest) ([]string, int, error) {
	args := append([]string(nil), req.Args...)
	port := 0
	var out []string
	for i := 0; i < len(args); i++ {
		t := args[i]
		switch {
		case t == "--host":
			i++ // replaced below
			continue
		case strings.HasPrefix(t, "--host="):
			continue
		case t == "--port" || t == "-p":
			if i+1 < len(args) {
				port, _ = strconv.Atoi(args[i+1])
			}
		case strings.HasPrefix(t, "--port="):
			port, _ = strconv.Atoi(strings.TrimPrefix(t, "--port="))
		case strings.HasPrefix(t, "--model="):
			p, err := a.resolve(strings.TrimPrefix(t, "--model="))
			if err != nil {
				return nil, 0, err
			}
			out = append(out, "--model="+p)
			continue
		case (t == "--lora" || t == "--lora-scaled") && i+1 < len(args):
			v, err := a.resolveLoras(args[i+1], t == "--lora-scaled")
			if err != nil {
				return nil, 0, err
			}
			out = append(out, t, v)
			i++
			continue
		case fileFlags[t] && i+1 < len(args):
			p, err := a.resolve(args[i+1])
			if err != nil {
				return nil, 0, err
			}
			out = append(out, t, p)
			i++
			continue
		}
		out = append(out, t)
	}
	if port < 1024 || port > 65535 {
		return nil, 0, fmt.Errorf("no usable --port in the command (got %d)", port)
	}
	out = append(out, "--host", a.s.bind)
	return out, port, nil
}

// freePort asks the system for a port llama-server can listen on here.
func (a *agent) freePort() (int, error) {
	l, err := net.Listen("tcp", net.JoinHostPort(a.s.bind, "0"))
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// withPort sets the --port of a prepared llama-server command.
func withPort(args []string, port int) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch t := args[i]; {
		case (t == "--port" || t == "-p") && i+1 < len(args):
			out = append(out, t, strconv.Itoa(port))
			i++
		case strings.HasPrefix(t, "--port="):
			out = append(out, "--port="+strconv.Itoa(port))
		default:
			out = append(out, t)
		}
	}
	return out
}

// resolveLoras finds each adapter of a --lora list (FILE,FILE) or a
// --lora-scaled list (FILE:SCALE,FILE:SCALE) on this node, keeping the scales.
func (a *agent) resolveLoras(v string, scaled bool) (string, error) {
	items := strings.Split(v, ",")
	for i, item := range items {
		file, scale := strings.TrimSpace(item), ""
		if scaled {
			if j := strings.LastIndex(file, ":"); j > 0 {
				file, scale = file[:j], file[j:]
			}
		}
		p, err := a.resolve(file)
		if err != nil {
			return "", err
		}
		items[i] = p + scale
	}
	return strings.Join(items, ","), nil
}

// resolve finds a model file on this node: the same path if it exists in a
// model folder, else the file with the same name (and as much of the same
// folder path as possible) in the model folders.
func (a *agent) resolve(p string) (string, error) {
	clean := filepath.Clean(p)
	for _, root := range a.s.models {
		if rel, err := filepath.Rel(root, clean); err == nil && !strings.HasPrefix(rel, "..") {
			if _, err := os.Stat(clean); err == nil {
				return clean, nil
			}
		}
	}
	a.rescan(false)
	a.mu.Lock()
	files, paths := a.files, a.paths
	a.mu.Unlock()
	f, ok := nodes.FindFile(files, p)
	if !ok {
		a.rescan(true) // copied there a moment ago?
		a.mu.Lock()
		files, paths = a.files, a.paths
		a.mu.Unlock()
		if f, ok = nodes.FindFile(files, p); !ok {
			return "", fmt.Errorf("model file %s is not in %s on node %s: copy it there (or mount the same models folder)",
				filepath.Base(p), strings.Join(a.s.models, ", "), a.s.name)
		}
	}
	return paths[f.Path], nil
}

// handleRun starts llama-server and streams its output for as long as the
// request lasts. When Argos hangs up (it unloads the model, or it stopped)
// llama-server is stopped.
func (a *agent) handleRun(w http.ResponseWriter, r *http.Request) {
	var req runRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "reading the run request: "+err.Error(), http.StatusBadRequest)
		return
	}
	args, port, err := a.prepare(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Argos may start a model again right after it stopped it, while the old
	// llama-server is still on its way out (it gets 15 seconds, see WaitDelay)
	for asked := time.Now(); ; {
		a.mu.Lock()
		old, busy := a.runs[port]
		if !busy {
			break // a.mu stays locked: the port is taken below
		}
		a.mu.Unlock()
		patience := time.Second // its stop may not have been noticed yet
		if old.ctx.Err() != nil {
			patience = 20 * time.Second
		}
		if time.Since(asked) > patience {
			http.Error(w, fmt.Sprintf("port %d is already used here by %s", port, old.Model), http.StatusConflict)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	// llama-server gets a port of its own here, not Argos's: Argos numbers
	// ports for its own machine, and on this one the same number may be
	// taken (another Argos, a llama.cpp of this PC's own), which made
	// llama-server stop at once with only "HTTP server error".
	local, err := a.freePort()
	if err != nil {
		a.mu.Unlock()
		http.Error(w, "no free port on this node for llama-server: "+err.Error(), http.StatusInternalServerError)
		return
	}
	args = withPort(args, local)
	run := &nodeRun{Run: nodes.Run{Port: port, Model: req.Model, GPUs: req.Env["HIP_VISIBLE_DEVICES"], Started: time.Now()}, local: local, cancel: cancel, ctx: ctx}
	a.runs[port] = run
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		if a.runs[port] == run {
			delete(a.runs, port)
		}
		a.mu.Unlock()
	}()

	cmd := exec.CommandContext(ctx, a.s.llama, args...)
	cmd.Env = os.Environ()
	for k, v := range req.Env {
		if passEnv.MatchString(k) {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Env = append(cmd.Env, cudaGPUEnv(req.Env, backend())...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 15 * time.Second
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		http.Error(w, "starting "+a.s.llama+": "+err.Error(), http.StatusInternalServerError)
		return
	}
	log("run: %s on port %d (here %d), GPU %s", req.Model, port, local, run.GPUs)
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		pw.Close()
		done <- err
	}()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	sc := bufio.NewScanner(pr)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		if _, err := w.Write(append(sc.Bytes(), '\n')); err != nil {
			cancel()
			break
		}
		if flusher != nil {
			flusher.Flush()
		}
	}
	io.Copy(io.Discard, pr)
	err = <-done
	log("run: %s on port %d ended: %v", req.Model, port, err)
	if ctx.Err() == nil {
		// always the last line: without it, Argos's side knows the node, not
		// the model, went away (run.go)
		if err == nil {
			fmt.Fprintf(w, "%s exit status 0\n", exitedLine)
		} else {
			fmt.Fprintf(w, "%s %v\n", exitedLine, err)
		}
	}
}

// handleProxy forwards to a llama-server this agent started, and only those.
func (a *agent) handleProxy(w http.ResponseWriter, r *http.Request) {
	port, err := strconv.Atoi(r.PathValue("port"))
	a.mu.Lock()
	run, ok := a.runs[port]
	a.mu.Unlock()
	if err != nil || !ok {
		http.Error(w, "no model running on that port here", http.StatusNotFound)
		return
	}
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort(a.s.bind, strconv.Itoa(run.local))}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = "/" + r.PathValue("rest")
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del("X-Argos-Node-Token")
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			http.Error(w, "llama-server on this node: "+err.Error(), http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}

// ----- heartbeat ---------------------------------------------------------------

func (a *agent) beat(ctx context.Context, client *http.Client) error {
	body, _ := json.Marshal(a.info())
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, a.s.argosURL+"/api/nodes/heartbeat", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.s.token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(msg, &e) == nil && e.Error != "" {
			return fmt.Errorf("argos answered %d: %s", resp.StatusCode, e.Error)
		}
		return fmt.Errorf("argos answered %d: %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (a *agent) heartbeats(ctx context.Context) {
	client := &http.Client{Timeout: 10 * time.Second}
	last := "start"
	for {
		err := a.beat(ctx, client)
		now := ""
		if err != nil {
			now = err.Error()
		}
		if now != last {
			if err != nil {
				log("cannot reach Argos at %s: %v", a.s.argosURL, err)
			} else {
				log("connected to Argos at %s as %s (Argos calls back on %s)", a.s.argosURL, a.s.name, a.s.advertise)
			}
			last = now
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(heartbeatEvery):
		}
	}
}

func log(format string, args ...any) {
	fmt.Fprintf(os.Stderr, time.Now().Format("2006-01-02 15:04:05")+" argos-node: "+format+"\n", args...)
}

func serve() error {
	s, err := loadSettings()
	if err != nil {
		return err
	}
	a := newAgent(s)
	a.readNames()
	a.rescan(true)
	info := a.info()
	log("%s: %d GPU(s), %d model file(s) in %s, llama-server %s", s.name, len(info.GPUs), len(info.Files), strings.Join(s.models, ", "), s.llama)
	if info.Problem != "" {
		log("warning: %s", info.Problem)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	srv := &http.Server{Addr: s.listen, Handler: a.handler(), ReadHeaderTimeout: 10 * time.Second}
	go a.heartbeats(ctx)
	go func() {
		<-ctx.Done()
		a.mu.Lock()
		for _, r := range a.runs {
			r.cancel()
		}
		a.mu.Unlock()
		sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	log("listening on %s", s.listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func check() error {
	s, err := loadSettings()
	if err != nil {
		return err
	}
	a := newAgent(s)
	a.readNames()
	a.rescan(true)
	info := a.info()
	fmt.Printf("node %s, Argos calls back on %s\n", s.name, s.advertise)
	fmt.Printf("llama-server: %s\n", s.llama)
	for _, g := range info.GPUs {
		fmt.Printf("GPU %s: %s %.1f GiB, %.1f GiB in use\n", g.ID, g.Name, g.TotalGiB, g.UsedGiB)
	}
	fmt.Printf("%d model file(s) in %s\n", len(info.Files), strings.Join(s.models, ", "))
	if info.Problem != "" {
		fmt.Println("problem:", info.Problem)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := a.beat(ctx, &http.Client{}); err != nil {
		return fmt.Errorf("Argos at %s: %w", s.argosURL, err)
	}
	fmt.Printf("Argos at %s accepted this node\n", s.argosURL)
	return nil
}
