// Package nodes lets one Argos use the GPUs of other machines.
//
// A node is another PC running argos-node next to its own llama.cpp. It dials
// in: every few seconds it posts its GPUs (total and used VRAM) and the .gguf
// files it has to /api/nodes/heartbeat on the main Argos. The pool then plans
// with the node's cards as well as its own, named "<node>:<id>" (pc2:0), and
// when it places a model there the model is started through the node instead
// of on this machine. Clients still talk to the main Argos only.
//
// The registry is process wide, like the pool's reading of other apps' VRAM:
// a config reload builds a new router and server, and the nodes must not
// disappear and reappear when it does.
package nodes

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Local is the name of this machine in a model's list of machines.
const Local = "local"

// Any in a model's list stands for every connected node, in name order.
const Any = "*"

// Auto in a model's list lets Argos choose: this machine or any online node
// with the model file, whichever it scores best when the model loads (its
// measured speed there, how busy it is, free VRAM). It replaces the rest of
// the list.
const Auto = "auto"

// TokenEnv names the environment variable that holds the shared node token,
// on Argos and on every node. Without it nodes are refused.
const TokenEnv = "ARGOS_NODE_TOKEN"

// OfflineAfter is how long a node may go without a heartbeat before the pool
// stops placing models on it.
const OfflineAfter = 20 * time.Second

// GPU is one card on a node. ID is what HIP_VISIBLE_DEVICES takes there.
type GPU struct {
	ID       string  `json:"id"`
	Name     string  `json:"name,omitempty"`
	TotalGiB float64 `json:"total_gib"`
	UsedGiB  float64 `json:"used_gib"`
	// read when the node can (rocm-smi, nvidia-smi); 0 = not known
	TempC   float64 `json:"temp_c,omitempty"`
	PowerW  float64 `json:"power_w,omitempty"`
	BusyPct float64 `json:"busy_pct,omitempty"`
	// Procs is what else runs on the card (not Argos's model servers), when
	// the node can see it: NVIDIA cards with the host's process list.
	Procs []GPUProc `json:"procs,omitempty"`
}

// GPUProc is one program on a card, outside Argos: "ffmpeg" in "unmanic",
// Count of them, using UsedGiB of the card's VRAM between them.
type GPUProc struct {
	Name      string  `json:"name"`
	Container string  `json:"container,omitempty"` // its container's name, or short id; "" = not in one
	Count     int     `json:"count"`
	UsedGiB   float64 `json:"used_gib"`
}

// System is the node's own machine, for the Cluster page. 0 = not known.
type System struct {
	CPUPercent   float64 `json:"cpu_percent"`
	Cores        int     `json:"cores"`
	Load1        float64 `json:"load1"`
	RAMTotalGiB  float64 `json:"ram_total_gib"`
	RAMUsedGiB   float64 `json:"ram_used_gib"`
	DiskTotalGiB float64 `json:"disk_total_gib"` // the disk of the first models folder
	DiskFreeGiB  float64 `json:"disk_free_gib"`
	UptimeS      int64   `json:"uptime_s"`
	OS           string  `json:"os,omitempty"`
}

// File is one model file on a node, path relative to its models folder.
type File struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// Run is a llama-server the node started for Argos.
type Run struct {
	Port    int       `json:"port"`
	Model   string    `json:"model,omitempty"`
	GPUs    string    `json:"gpus,omitempty"`
	Started time.Time `json:"started"`
}

// Info is what a node reports in each heartbeat.
type Info struct {
	Name       string  `json:"name"`
	URL        string  `json:"url"` // where Argos reaches the node
	Version    string  `json:"version,omitempty"`
	Host       string  `json:"host,omitempty"`
	Backend    string  `json:"backend,omitempty"` // rocm, cuda
	ReserveGiB float64 `json:"reserve_gib"`       // kept free on each card
	GPUs       []GPU   `json:"gpus"`
	Files      []File  `json:"files"`
	Runs       []Run   `json:"runs"`
	Problem    string  `json:"problem,omitempty"` // e.g. llama-server not found
	System     *System `json:"system,omitempty"`  // older nodes send none
	// RPC: the node can lend its GPUs to a model split across PCs (it has
	// llama.cpp's ggml-rpc-server); Argos asks it to start one per split run.
	RPC bool `json:"rpc,omitempty"`
	// Copy: Argos may write model files into the node's models folder (it is
	// writable and ARGOS_NODE_COPY is not off). CopyURL is where to send them,
	// when that differs from URL (a direct link between the PCs).
	Copy    bool   `json:"copy,omitempty"`
	CopyURL string `json:"copy_url,omitempty"`
}

// Node is a node as the registry knows it.
type Node struct {
	Info
	LastSeen time.Time `json:"last_seen"`
	Online   bool      `json:"online"`
	// Disabled is set from the GPU nodes page: the pool places nothing on the
	// node while it is set, even when the node is online.
	Disabled bool `json:"disabled"`
	// TakenOffline: nothing on the node may be used, not even by a model's
	// own command (see Offline).
	TakenOffline bool `json:"taken_offline"`
}

// usable reports whether the pool may place models on the node.
func (n Node) usable() bool { return n.Online && !n.Disabled && !n.TakenOffline }

// Card is one node GPU as the pool sees it.
type Card struct {
	ID       string // "<node>:<gpu id>"
	Node     string
	GPU      string
	TotalGiB float64
	UsedGiB  float64
	Reserve  float64
	BusyPct  float64 // compute busy, 0-100; 0 also when the node cannot read it
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ValidName reports whether s can name a node: lower case letters, digits,
// - and _, and not "local".
func ValidName(s string) bool {
	return validName.MatchString(s) && s != Local && s != Auto && s != "default"
}

var cardList = regexp.MustCompile(`^[0-9]{1,2}(\+[0-9]{1,2}){0,15}$`)

// SplitMachine splits a pick entry that names cards: "codebox:1" is card 1 of
// codebox, "local:0+1" cards 0 and 1 of this machine (a tensor split over
// them), "codebox" the whole node. cards is nil for a whole machine.
func SplitMachine(entry string) (machine string, cards []string) {
	m, list, ok := strings.Cut(entry, ":")
	if !ok || list == "" {
		return entry, nil
	}
	return m, strings.Split(list, "+")
}

// MachineEntry is the pick entry for cards on machine; no cards is the whole machine.
func MachineEntry(machine string, cards []string) string {
	if len(cards) == 0 {
		return machine
	}
	return machine + ":" + strings.Join(cards, "+")
}

// validEntry reports whether a pick entry is a machine, or cards on one.
func validEntry(m string) bool {
	base, cards := SplitMachine(m)
	if cards == nil {
		return base == Local || base == Any || base == Auto || ValidName(base)
	}
	_, list, _ := strings.Cut(m, ":")
	return (base == Local || ValidName(base)) && cardList.MatchString(list)
}

// CardID is the pool's id for GPU gpu on node.
func CardID(node, gpu string) string { return node + ":" + gpu }

// SplitCard splits a pool card id. A plain id ("0") is a card on this machine
// and returns node "".
func SplitCard(id string) (node, gpu string) {
	if n, g, ok := strings.Cut(id, ":"); ok {
		return n, g
	}
	return "", id
}

// Registry holds the connected nodes and the machine each model was set to
// run on from the Nodes page.
type Registry struct {
	mu    sync.RWMutex
	nodes map[string]*Node
	now   func() time.Time

	prefsPath string
	prefs     map[string][]string // model -> machines, set on the Nodes page
	off       map[string]bool     // nodes switched off on the Nodes page
	spread    map[string]bool     // models run as a copy on every machine in their pick
	def       []string            // machines for models with no pick, set on the Cluster page
	split     map[string]bool     // models run as one copy over every machine in their pick (RPC)
	priority  map[string]int      // machine -> rank for "auto": higher is tried first; 0 is neutral
	offline   map[string]string   // nodes and cards nothing may use -> why (offline.go)
	copyOn    bool                // copy a model's missing files to the PC it is placed on (copy.go)
	// perPC is what differs in a model's launch on one machine (pcsettings.go).
	perPC map[string]map[string]PCSettings

	copyMu    sync.Mutex
	copyLocks map[string]*sync.Mutex // one copy at a time per node and file

	token func() string
}

// NewRegistry returns an empty registry reading its token from the
// environment.
func NewRegistry() *Registry {
	return &Registry{
		nodes:    map[string]*Node{},
		prefs:    map[string][]string{},
		off:      map[string]bool{},
		spread:   map[string]bool{},
		split:    map[string]bool{},
		priority: map[string]int{},
		offline:  map[string]string{},
		perPC:    map[string]map[string]PCSettings{},
		now:      time.Now,
		token:    func() string { return strings.TrimSpace(os.Getenv(TokenEnv)) },
	}
}

// Default is the registry Argos uses.
var Default = NewRegistry()

// SetClock replaces the clock, for tests.
func (r *Registry) SetClock(now func() time.Time) {
	r.mu.Lock()
	r.now = now
	r.mu.Unlock()
}

// SetToken replaces the token source, for tests.
func (r *Registry) SetToken(tok string) {
	r.mu.Lock()
	r.token = func() string { return tok }
	r.mu.Unlock()
}

// Token is the shared node token, "" when nodes are off.
func (r *Registry) Token() string {
	r.mu.RLock()
	f := r.token
	r.mu.RUnlock()
	return f()
}

// CheckToken compares a sent token with the configured one in constant time.
// An unset token refuses everyone.
func (r *Registry) CheckToken(sent string) bool {
	want := r.Token()
	if want == "" || sent == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(sent), []byte(want)) == 1
}

// ErrBadInfo is returned for a heartbeat that cannot be used.
var ErrBadInfo = errors.New("bad node heartbeat")

// Update records a heartbeat.
func (r *Registry) Update(info Info) error {
	info.Name = strings.TrimSpace(info.Name)
	if !ValidName(info.Name) {
		return fmt.Errorf("%w: name %q must be lower case letters, digits, - or _ (and not %q)", ErrBadInfo, info.Name, Local)
	}
	if !strings.HasPrefix(info.URL, "http://") && !strings.HasPrefix(info.URL, "https://") {
		return fmt.Errorf("%w: url %q must start with http:// or https://", ErrBadInfo, info.URL)
	}
	info.URL = strings.TrimRight(info.URL, "/")
	if info.ReserveGiB < 0 {
		info.ReserveGiB = 0
	}
	for i := range info.GPUs {
		if info.GPUs[i].ID == "" {
			info.GPUs[i].ID = strconv.Itoa(i)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.nodes[info.Name] = &Node{Info: info, LastSeen: r.now()}
	return nil
}

// Forget removes a node; it comes back with its next heartbeat.
func (r *Registry) Forget(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.nodes[name]
	delete(r.nodes, name)
	return ok
}

// List returns every node seen since Argos started, by name, with Online set.
func (r *Registry) List() []Node {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()
	out := make([]Node, 0, len(r.nodes))
	for _, n := range r.nodes {
		c := *n
		c.Online = now.Sub(n.LastSeen) <= OfflineAfter
		c.Disabled = r.off[n.Name]
		c.TakenOffline = r.nodeOfflineLocked(n)
		c.GPUs = slices.Clone(n.GPUs)
		c.Files = slices.Clone(n.Files)
		c.Runs = slices.Clone(n.Runs)
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Online returns the nodes the pool may use, by name: the ones that sent a
// heartbeat recently and are not switched off.
func (r *Registry) Online() []Node {
	var out []Node
	for _, n := range r.List() {
		if n.usable() {
			out = append(out, n)
		}
	}
	return out
}

// Get returns one node, online or not.
func (r *Registry) Get(name string) (Node, bool) {
	for _, n := range r.List() {
		if n.Name == name {
			return n, true
		}
	}
	return Node{}, false
}

// Cards returns every GPU of every online node, without those taken offline.
func (r *Registry) Cards() []Card {
	var out []Card
	for _, n := range r.Online() {
		for _, g := range n.GPUs {
			if r.CardOffline(CardID(n.Name, g.ID)) {
				continue
			}
			out = append(out, Card{ID: CardID(n.Name, g.ID), Node: n.Name, GPU: g.ID,
				TotalGiB: g.TotalGiB, UsedGiB: g.UsedGiB, Reserve: n.ReserveGiB, BusyPct: g.BusyPct})
		}
	}
	return out
}

// LiveUsed is the VRAM in use on each online node card, keyed by pool card id.
func (r *Registry) LiveUsed() map[string]float64 {
	out := map[string]float64{}
	for _, c := range r.Cards() {
		out[c.ID] = c.UsedGiB
	}
	return out
}

// LiveBusy is how busy each online node card's compute is (0-100 %), keyed
// by pool card id.
func (r *Registry) LiveBusy() map[string]float64 {
	out := map[string]float64{}
	for _, c := range r.Cards() {
		out[c.ID] = c.BusyPct
	}
	return out
}

// FindFile looks for the model file argosPath on a node by its name and
// returns its size. A file in a subfolder matches on as much of its path as
// the two sides share, so models/qwen/x.gguf finds qwen/x.gguf.
func FindFile(files []File, argosPath string) (File, bool) {
	base := filepath.Base(argosPath)
	if base == "" || base == "." || base == "/" {
		return File{}, false
	}
	var best File
	bestScore := -1
	for _, f := range files {
		if filepath.Base(f.Path) != base {
			continue
		}
		if s := sharedTail(f.Path, argosPath); s > bestScore {
			best, bestScore = f, s
		}
	}
	return best, bestScore >= 0
}

// sharedTail counts the path parts two paths share at their end.
func sharedTail(a, b string) int {
	pa := strings.Split(filepath.ToSlash(filepath.Clean(a)), "/")
	pb := strings.Split(filepath.ToSlash(filepath.Clean(b)), "/")
	n := 0
	for n < len(pa) && n < len(pb) && pa[len(pa)-1-n] == pb[len(pb)-1-n] {
		n++
	}
	return n
}

// HasFile reports whether the online node has the model file, and its size.
// A switched-off node has none.
func (r *Registry) HasFile(node, argosPath string) (int64, bool) {
	n, ok := r.Get(node)
	if !ok || !n.usable() {
		return 0, false
	}
	f, ok := FindFile(n.Files, argosPath)
	return f.Bytes, ok
}

// URL is where Argos reaches a node, "" when it is not online or switched off.
func (r *Registry) URL(node string) string {
	n, ok := r.Get(node)
	if !ok || !n.usable() {
		return ""
	}
	return n.URL
}

// ----- where each model runs ------------------------------------------------

// LoadPrefs reads the picks made on the Nodes page from path (JSON, model ->
// machines). A missing file is no picks. An empty path keeps picks in memory.
func (r *Registry) LoadPrefs(path string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if path == "" {
		r.prefsPath = "" // picks stay in memory, across a reload too
		return nil
	}
	r.prefsPath = path
	r.prefs = map[string][]string{}
	r.off = map[string]bool{}
	r.spread = map[string]bool{}
	r.split = map[string]bool{}
	r.priority = map[string]int{}
	r.offline = map[string]string{}
	r.perPC = map[string]map[string]PCSettings{}
	r.copyOn = false
	r.def = nil
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var saved struct {
		Models map[string][]string `json:"models"`
		Off    []string            `json:"off"`
		Spread []string            `json:"spread"`
		Def    []string            `json:"default"`
		Split  []string            `json:"split"`
		Prio   map[string]int      `json:"priority"`
		Gone   map[string]string   `json:"offline"`
		Copy   bool                `json:"copy"`

		PerPC map[string]map[string]PCSettings `json:"per_pc"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return fmt.Errorf("reading %s: %w", path, err)
	}
	for _, n := range saved.Off {
		if ValidName(n) {
			r.off[n] = true
		}
	}
	for target, note := range saved.Gone {
		if ValidTarget(target) {
			r.offline[target] = cleanNote(note)
		}
	}
	for m, where := range saved.Models {
		if clean := CleanMachines(where); len(clean) > 0 {
			r.prefs[m] = clean
		}
	}
	r.def = CleanMachines(saved.Def)
	r.copyOn = saved.Copy
	for m, by := range saved.PerPC {
		for pc, s := range by {
			if (pc == Local || ValidName(pc)) && s.check() == nil && !s.empty() {
				if r.perPC[m] == nil {
					r.perPC[m] = map[string]PCSettings{}
				}
				r.perPC[m][pc] = s
			}
		}
	}
	for m, v := range saved.Prio {
		if (m == Local || ValidName(m)) && v != 0 && v >= -PriorityMax && v <= PriorityMax {
			r.priority[m] = v
		}
	}
	for _, m := range saved.Split {
		if splitOK(r.prefs[m]) == nil {
			r.split[m] = true
		}
	}
	for _, m := range saved.Spread {
		if len(SpreadMachines(r.prefs[m])) > 1 {
			r.spread[m] = true
		}
	}
	return nil
}

// Pref is the machines a model was set to on the Nodes page, nil when it
// follows the config.
func (r *Registry) Pref(model string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.prefs[model])
}

// Prefs returns every pick.
func (r *Registry) Prefs() map[string][]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string][]string, len(r.prefs))
	for k, v := range r.prefs {
		out[k] = slices.Clone(v)
	}
	return out
}

// SetPref sets where a model runs; nil or empty goes back to the config. It is
// saved to the prefs file when there is one.
func (r *Registry) SetPref(model string, machines []string) error {
	clean := CleanMachines(machines)
	if len(machines) > 0 && len(clean) == 0 {
		return fmt.Errorf("no valid machine in %v: use %q, %q or a node name", machines, Local, Any)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(clean) == 0 {
		delete(r.prefs, model)
	} else {
		r.prefs[model] = clean
	}
	delete(r.spread, model) // a plain pick runs one copy
	delete(r.split, model)  // on one machine
	return r.saveLocked()
}

// DefaultPick is where models with no pick of their own run, set on the
// Cluster page; nil follows the config (pool.nodes default).
func (r *Registry) DefaultPick() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return slices.Clone(r.def)
}

// SetDefaultPick sets where models with no pick run; empty goes back to the
// config. Saved with the picks.
func (r *Registry) SetDefaultPick(machines []string) error {
	clean := CleanMachines(machines)
	if len(machines) > 0 && len(clean) == 0 {
		return fmt.Errorf("no valid machine in %v: use %q, %q, %q or a node name", machines, Local, Any, Auto)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.def = clean
	return r.saveLocked()
}

// PriorityMax bounds a machine's priority either way.
const PriorityMax = 9

// Priority is each machine's rank for "auto" placement (higher first); a
// machine not listed is 0, neutral.
func (r *Registry) Priority() map[string]int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]int, len(r.priority))
	for k, v := range r.priority {
		out[k] = v
	}
	return out
}

// SetPriority replaces every machine's rank; 0 or a machine left out is
// neutral. Saved with the picks.
func (r *Registry) SetPriority(ranks map[string]int) error {
	clean := map[string]int{}
	for m, v := range ranks {
		m = strings.TrimSpace(strings.ToLower(m))
		if m != Local && !ValidName(m) {
			return fmt.Errorf("%q cannot name a machine: use %q or a node name", m, Local)
		}
		if v < -PriorityMax || v > PriorityMax {
			return fmt.Errorf("priority for %s must be from %d to %d", m, -PriorityMax, PriorityMax)
		}
		if v != 0 {
			clean[m] = v
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.priority = clean
	return r.saveLocked()
}

// saveLocked writes the picks and switched-off nodes to the prefs file, when
// there is one. r.mu must be held.
func (r *Registry) saveLocked() error {
	if r.prefsPath == "" {
		return nil
	}
	off := make([]string, 0, len(r.off))
	for n := range r.off {
		off = append(off, n)
	}
	sort.Strings(off)
	spread := make([]string, 0, len(r.spread))
	for m := range r.spread {
		spread = append(spread, m)
	}
	sort.Strings(spread)
	split := make([]string, 0, len(r.split))
	for m := range r.split {
		split = append(split, m)
	}
	sort.Strings(split)
	saved := map[string]any{"models": r.prefs, "off": off, "spread": spread, "split": split}
	if len(r.def) > 0 {
		saved["default"] = r.def
	}
	if len(r.priority) > 0 {
		saved["priority"] = r.priority
	}
	if len(r.offline) > 0 {
		saved["offline"] = r.offline
	}
	if r.copyOn {
		saved["copy"] = true
	}
	if len(r.perPC) > 0 {
		saved["per_pc"] = r.perPC
	}
	data, _ := json.MarshalIndent(saved, "", "  ")
	tmp := r.prefsPath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, r.prefsPath)
}

// SpreadMachines is the machines a spread model gets a copy on: its pick
// without "*" and "auto" (a copy needs a named machine), in order.
func SpreadMachines(pick []string) []string {
	var out []string
	for _, m := range pick {
		if m != Any && m != Auto {
			out = append(out, m)
		}
	}
	return out
}

// SetSpread sets where a model runs and whether it runs on all of those
// machines at once: one copy on each, requests shared between them. A spread
// needs two machines or more. It applies when Argos next reloads its config.
func (r *Registry) SetSpread(model string, machines []string, spread bool) error {
	clean := CleanMachines(machines)
	if spread && len(SpreadMachines(clean)) < 2 {
		return fmt.Errorf("running on several machines at once needs two of them, by name; got %v", machines)
	}
	if len(machines) > 0 && len(clean) == 0 {
		return fmt.Errorf("no valid machine in %v: use %q, %q or a node name", machines, Local, Any)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(clean) == 0 {
		delete(r.prefs, model)
	} else {
		r.prefs[model] = clean
	}
	if spread {
		r.spread[model] = true
	} else {
		delete(r.spread, model)
	}
	delete(r.split, model)
	return r.saveLocked()
}

// splitOK checks a pick for a split: this machine (it runs llama-server and
// holds the model file) and at least one node by name.
func splitOK(pick []string) error {
	ms := SpreadMachines(pick)
	if !slices.Contains(ms, Local) || len(ms) < 2 {
		return fmt.Errorf("splitting a model across PCs needs this machine (%q) and at least one node by name; got %v", Local, pick)
	}
	return nil
}

// SetSplit runs a model as one copy whose layers are spread over this
// machine's GPUs and every named node's GPUs, through llama.cpp's RPC
// (ggml-rpc-server on each node). It applies the next time the model loads.
func (r *Registry) SetSplit(model string, machines []string) error {
	clean := CleanMachines(machines)
	if err := splitOK(clean); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.prefs[model] = SpreadMachines(clean)
	r.split[model] = true
	delete(r.spread, model)
	return r.saveLocked()
}

// Split is the machines a split model runs over ("local" first), nil when
// the model is not split.
func (r *Registry) Split(model string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if !r.split[model] {
		return nil
	}
	ms := SpreadMachines(r.prefs[model])
	slices.SortStableFunc(ms, func(a, b string) int {
		switch {
		case a == Local:
			return -1
		case b == Local:
			return 1
		}
		return 0
	})
	return ms
}

// Spread reports the spread models and their machines.
func (r *Registry) Spread() map[string][]string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := map[string][]string{}
	for m := range r.spread {
		if ms := SpreadMachines(r.prefs[m]); len(ms) > 1 {
			out[m] = ms
		}
	}
	return out
}

// SetDisabled switches a node off (or back on). A switched-off node keeps
// sending heartbeats and stays listed, but the pool places nothing on it and
// models that list it run elsewhere. Saved with the picks.
func (r *Registry) SetDisabled(name string, off bool) error {
	if !ValidName(name) {
		return fmt.Errorf("%q cannot name a node", name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if off {
		r.off[name] = true
	} else {
		delete(r.off, name)
	}
	return r.saveLocked()
}

// Disabled reports whether a node is switched off.
func (r *Registry) Disabled(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.off[name]
}

// CleanMachines drops invalid and repeated entries from a list of machines.
func CleanMachines(in []string) []string {
	var out []string
	for _, m := range in {
		m = strings.TrimSpace(strings.ToLower(m))
		if !validEntry(m) {
			continue
		}
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

// Expand turns a list of machines into names in order: "*" becomes every
// online node not already listed, in name order. Nodes that are not online
// are kept (the caller skips them); Local stays Local.
func (r *Registry) Expand(machines []string) []string {
	var out []string
	for _, m := range machines {
		if m != Any {
			if !slices.Contains(out, m) {
				out = append(out, m)
			}
			continue
		}
		listed := func(name string) bool {
			for _, x := range append(slices.Clone(machines), out...) {
				if b, _ := SplitMachine(x); b == name {
					return true
				}
			}
			return false
		}
		for _, n := range r.Online() {
			if !listed(n.Name) {
				out = append(out, n.Name)
			}
		}
	}
	return out
}
