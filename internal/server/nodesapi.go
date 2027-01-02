package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/router"
)

// Nodes: other PCs that run argos-node and lend their GPUs to this Argos.
//
//	POST   /api/nodes/heartbeat      a node reports itself (node token, not a key)
//	GET    /api/nodes                machines, their GPUs, and where each model may run
//	GET    /api/nodes/files          the model files each node has (for the Models library)
//	PUT    /api/nodes/models/{model} {"machines": ["pc2", "local"]}, [] = back to the config
//	PUT    /api/nodes/copy           {"enabled": true}: copy a model's missing files to the node it is placed on
//	PUT    /api/nodes/settings       {"model", "machine", "flags", "vram_gib"}: what differs on one PC; empty removes
//	PUT    /api/nodes/{name}         {"enabled": false} switches a node off (its models unload)
//	PUT    /api/nodes/offline        {"target": "pc2" | "pc2:0" | "0", "offline": true, "note": "fan broken"}
//	                                 nothing Argos starts may use that node or GPU (offline.go)
//	DELETE /api/nodes/{name}         forget a node until its next heartbeat

const maxHeartbeatBytes = 4 << 20 // a node with thousands of model files is still well under this

func bearer(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if v, ok := strings.CutPrefix(auth, "Bearer "); ok {
		return strings.TrimSpace(v)
	}
	return strings.TrimSpace(r.Header.Get("X-Argos-Node-Token"))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// handleNodeHeartbeat takes a node's report. It is not behind the API key
// chain: a node proves itself with the shared node token instead.
func (s *Server) handleNodeHeartbeat(w http.ResponseWriter, r *http.Request) {
	if nodes.Default.Token() == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false,
			"error": "nodes are off on this Argos: set " + nodes.TokenEnv + " on Argos and on the node to the same value"})
		return
	}
	if !nodes.Default.CheckToken(bearer(r)) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false,
			"error": "wrong node token: " + nodes.TokenEnv + " must be the same on Argos and the node"})
		return
	}
	var info nodes.Info
	body := http.MaxBytesReader(w, r.Body, maxHeartbeatBytes)
	if err := json.NewDecoder(body).Decode(&info); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "reading the heartbeat: " + err.Error()})
		return
	}
	before, known := nodes.Default.Get(info.Name)
	if err := nodes.Default.Update(info); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if !known {
		s.proxylog.Infof("nodes: %s connected from %s with %d GPU(s) and %d model file(s)", info.Name, info.URL, len(info.GPUs), len(info.Files))
	} else if !before.Online {
		s.proxylog.Infof("nodes: %s is back", info.Name)
	}
	if !known || !before.Online {
		s.sendHome(info.Name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.build.Version})
}

// nodeModel is one model on the Nodes page.
type nodeModel struct {
	ID         string   `json:"id"`
	Configured []string `json:"configured"`     // from the config
	Pick       []string `json:"pick,omitempty"` // set on the Nodes page
	File       string   `json:"file,omitempty"`
	FileOn     []string `json:"file_on"` // connected nodes that have its file
	State      string   `json:"state"`
	Cards      []string `json:"cards"`
	Machine    string   `json:"machine,omitempty"` // where it runs now
	Spread     bool     `json:"spread,omitempty"`  // a copy on each picked machine at once
	Split      bool     `json:"split,omitempty"`   // one copy over the picked machines' GPUs (RPC)
	SizeGiB    float64  `json:"size_gib"`
	// Speeds is its measured writing speed (tokens/s) on each machine it
	// answered on; "auto" placement prefers the fastest.
	Speeds map[string]float64 `json:"speeds,omitempty"`
	// Blocked says why it cannot start while something is offline.
	Blocked string `json:"blocked,omitempty"`
	// PC is what differs in its launch on a machine.
	PC map[string]nodes.PCSettings `json:"pc_settings,omitempty"`
}

type nodesView struct {
	Enabled   bool                    `json:"enabled"`    // a node token is set
	Placement bool                    `json:"placement"`  // the pool places models on cards
	PicksSave bool                    `json:"picks_save"` // picks survive a restart
	Copy      bool                    `json:"copy"`       // missing model files are copied to the node
	Local     []router.PoolCardStatus `json:"local"`
	Nodes     []nodeView              `json:"nodes"`
	Models    []nodeModel             `json:"models"`
	// DefaultPick is where models with no pick of their own run, set on the
	// Cluster page; empty follows the config (ConfigDefault).
	DefaultPick   []string `json:"default_pick"`
	ConfigDefault []string `json:"config_default"`
	// Priority ranks machines for "auto" placement: higher first; a machine
	// not listed is 0, neutral.
	Priority map[string]int `json:"priority"`
	// Offline is every node and GPU taken offline, with its reason.
	Offline map[string]string `json:"offline"`
	// Unlinked is the remote-llama backends, with their models, that Argos
	// cannot tie to a node: an offline node does not stop those.
	Unlinked map[string][]string `json:"unlinked_launchers,omitempty"`
}

type nodeView struct {
	nodes.Node
	Cards []router.PoolCardStatus `json:"cards"`
}

func (s *Server) handleAPINodes(w http.ResponseWriter, r *http.Request) {
	pc := s.cfg.Routing.Router.Settings.Pool
	view := nodesView{Enabled: nodes.Default.Token() != "", PicksSave: pc.Nodes.PrefsFile != "",
		Local: []router.PoolCardStatus{}, Nodes: []nodeView{}, Models: []nodeModel{},
		DefaultPick: nodes.Default.DefaultPick(), ConfigDefault: pc.MachinesFor(""), Priority: nodes.Default.Priority(),
		Offline: nodes.Default.Offline(), Unlinked: s.unlinkedLaunchers(), Copy: nodes.Default.CopyOn()}
	if view.DefaultPick == nil {
		view.DefaultPick = []string{}
	}
	speeds := router.Speeds.All()

	var st router.PoolStatus
	if reporter, ok := s.local.(router.PoolReporter); ok {
		st = s.poolStatus(reporter)
		view.Placement = st.Placement
	}
	byNode := map[string][]router.PoolCardStatus{}
	for _, c := range st.Cards {
		if c.Node == "" {
			view.Local = append(view.Local, c)
		} else {
			byNode[c.Node] = append(byNode[c.Node], c)
		}
	}
	all := nodes.Default.List()
	for _, n := range all {
		cards := byNode[n.Name]
		if cards == nil {
			cards = []router.PoolCardStatus{}
		}
		n.Files = nil // the list can be long; the models below say who has what
		view.Nodes = append(view.Nodes, nodeView{Node: n, Cards: cards})
	}

	picks := nodes.Default.Prefs()
	spread := nodes.Default.Spread()
	running := map[string][]string{} // spread model -> machines its copies run on now
	for _, m := range st.Models {
		if mach := spreadCopyMachine(s.cfg, m.ID); mach != "" && m.State != "stopped" {
			base := m.ID[:strings.LastIndex(m.ID, "--mm")]
			running[base] = append(running[base], mach)
		}
	}
	for _, m := range st.Models {
		if spreadCopyMachine(s.cfg, m.ID) != "" {
			continue // shown as its model, below
		}
		nm := nodeModel{ID: m.ID, Configured: pc.MachinesFor(m.ID), Pick: picks[m.ID], State: m.State,
			Cards: m.Cards, SizeGiB: m.SizeGiB, FileOn: []string{}, Speeds: speeds[m.ID], Blocked: m.Blocked, PC: nodes.Default.PCAll(m.ID)}
		if mc, ok := s.cfg.Models[m.ID]; ok {
			if argv, err := mc.SanitizedCommand(); err == nil {
				nm.File = modelArg(argv)
			}
		}
		if nm.File != "" {
			for _, n := range all {
				if _, ok := nodes.Default.HasFile(n.Name, nm.File); ok {
					nm.FileOn = append(nm.FileOn, n.Name)
				}
			}
		}
		if m.State != "stopped" && len(m.Cards) > 0 {
			nm.Machine = nodes.Local
			if n, _ := nodes.SplitCard(m.Cards[0]); n != "" {
				nm.Machine = n
			}
		}
		if len(nodes.Default.Split(m.ID)) > 1 {
			nm.Split = true
			if m.State != "stopped" && len(m.Cards) > 0 {
				var on []string
				for _, c := range m.Cards {
					n, _ := nodes.SplitCard(c)
					if n == "" {
						n = nodes.Local
					}
					if !slices.Contains(on, n) {
						on = append(on, n)
					}
				}
				nm.Machine = strings.Join(on, " + ")
			}
		}
		if _, ok := spread[m.ID]; ok {
			nm.Spread = true
			nm.Machine = strings.Join(running[m.ID], " + ")
			if nm.Machine != "" {
				nm.State = "ready"
			}
		}
		view.Models = append(view.Models, nm)
	}
	writeJSON(w, http.StatusOK, view)
}

// handleAPINodeDefault sets where models with no pick of their own run
// ({"machines":["auto"]}, say); an empty list follows the config again.
func (s *Server) handleAPINodeDefault(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Machines []string `json:"machines"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := nodes.Default.SetDefaultPick(body.Machines); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	def := nodes.Default.DefaultPick()
	if def == nil {
		def = []string{}
	}
	s.proxylog.Infof("nodes: models with no pick run on %v", def)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "default_pick": def})
}

// handleAPINodePriority ranks the machines for Any PC placement:
// {"priority":{"pc2":2,"local":1}}; left out or 0 is neutral.
func (s *Server) handleAPINodePriority(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Priority map[string]int `json:"priority"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := nodes.Default.SetPriority(body.Priority); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.proxylog.Infof("nodes: Any PC priority %v", nodes.Default.Priority())
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "priority": nodes.Default.Priority()})
}

// nodeFiles is one node's model files, for the Models library: a model whose
// file is only on a node is listed there too, marked with the node.
type nodeFiles struct {
	Name     string       `json:"name"`
	Online   bool         `json:"online"`
	Disabled bool         `json:"disabled"`
	Files    []nodes.File `json:"files"`
}

func (s *Server) handleAPINodeFiles(w http.ResponseWriter, r *http.Request) {
	out := []nodeFiles{}
	for _, n := range nodes.Default.List() {
		files := n.Files
		if files == nil {
			files = []nodes.File{}
		}
		out = append(out, nodeFiles{Name: n.Name, Online: n.Online, Disabled: n.Disabled, Files: files})
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": nodes.Default.Token() != "", "nodes": out})
}

// modelArg is the -m path of a command.
func modelArg(argv []string) string {
	for i, t := range argv {
		if (t == "-m" || t == "--model") && i+1 < len(argv) {
			return argv[i+1]
		}
		if v, ok := strings.CutPrefix(t, "--model="); ok {
			return v
		}
	}
	return ""
}

func (s *Server) handleAPINodeModel(w http.ResponseWriter, r *http.Request) {
	model := strings.TrimPrefix(r.PathValue("model"), "/")
	if real, ok := s.cfg.RealModelName(model); ok {
		model = real
	}
	if _, ok := s.cfg.Models[model]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "no model " + model})
		return
	}
	var body struct {
		Machines []string `json:"machines"`
		Spread   bool     `json:"spread"` // a copy on each machine at once
		Split    bool     `json:"split"`  // one copy over all of them (RPC)
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	_, wasSpread := nodes.Default.Spread()[model]
	var err error
	if body.Split {
		err = nodes.Default.SetSplit(model, body.Machines)
		if err == nil {
			msg := "splits over " + strings.Join(nodes.Default.Pref(model), " + ")
			s.proxylog.Infof("nodes: %s %s (RPC) from its next load", model, msg)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model, "pick": nodes.Default.Pref(model), "split": true,
				"note": "it loads split across these PCs next time; unload it to move it now"})
			return
		}
	} else if body.Spread {
		err = nodes.Default.SetSpread(model, body.Machines, true)
	} else {
		err = nodes.Default.SetPref(model, body.Machines)
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	pick := nodes.Default.Pref(model)
	if body.Spread || wasSpread {
		// the copies are made when the config is built: build it again
		s.proxylog.Infof("nodes: %s runs on %s %s; reloading", model, strings.Join(pick, ", "),
			map[bool]string{true: "at once", false: "(one copy)"}[body.Spread])
		if s.reload != nil {
			go s.reload()
		}
		note := "Argos reloads to start the copies; each loads on its first request"
		if !body.Spread {
			note = "Argos reloads to stop the extra copies"
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model, "pick": pick, "spread": body.Spread, "note": note})
		return
	}
	if len(pick) == 0 {
		s.proxylog.Infof("nodes: %s follows the config again (%s)", model, strings.Join(s.cfg.Routing.Router.Settings.Pool.MachinesFor(model), ", "))
	} else {
		s.proxylog.Infof("nodes: %s runs on %s from its next load", model, strings.Join(pick, ", "))
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model, "pick": pick,
		"note": "applies the next time the model loads; unload it to move it now"})
}

// handleAPINodeEnabled switches a node off or back on. Off, the pool places
// nothing on it and the models running there are unloaded, so their next
// request starts them on another machine in their list (or this one).
func (s *Server) handleAPINodeEnabled(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Enabled == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": `send {"enabled": true} or {"enabled": false}`})
		return
	}
	if err := nodes.Default.SetDisabled(name, !*body.Enabled); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var unloaded []string
	if !*body.Enabled {
		if reporter, ok := s.local.(router.PoolReporter); ok {
			for _, m := range s.poolStatus(reporter).Models {
				if m.State == "stopped" {
					continue
				}
				for _, c := range m.Cards {
					if n, _ := nodes.SplitCard(c); n == name {
						unloaded = append(unloaded, m.ID)
						break
					}
				}
			}
		}
		if len(unloaded) > 0 {
			s.local.Unload(0, unloaded...)
		}
		s.proxylog.Infof("nodes: %s switched off; unloaded %d model(s) running there", name, len(unloaded))
	} else {
		s.proxylog.Infof("nodes: %s switched back on", name)
		s.sendHome(name)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "name": name, "enabled": *body.Enabled,
		"unloaded": unloaded, "saved": s.cfg.Routing.Router.Settings.Pool.Nodes.PrefsFile != ""})
}

func (s *Server) handleAPINodeForget(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !nodes.Default.Forget(name) {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "no node " + name})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// homeward is the pool's list of idle models to send back to a node.
type homeward interface {
	Homeward(node string, running []string) []string
}

// sendHome unloads the idle models that run here (or on another node) only
// because node was gone or off when they were asked for, now that node is
// back: their next request loads them on node, their first pick, and the
// room they held here is free again. A model in use is left alone.
func (s *Server) sendHome(node string) {
	reporter, ok := s.local.(router.PoolReporter)
	if !ok {
		return
	}
	hw, ok := s.local.(homeward)
	if !ok {
		return
	}
	var running []string
	for _, m := range s.poolStatus(reporter).Models {
		if m.State != "stopped" {
			running = append(running, m.ID)
		}
	}
	ids := hw.Homeward(node, running)
	if len(ids) == 0 {
		return
	}
	s.proxylog.Infof("nodes: %s is back; unloading %v so they load there next time", node, ids)
	go s.local.Unload(0, ids...)
}
