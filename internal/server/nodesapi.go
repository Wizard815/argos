package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/router"
)

// Nodes: other PCs that run argos-node and lend their GPUs to this Argos.
//
//	POST   /api/nodes/heartbeat      a node reports itself (node token, not a key)
//	GET    /api/nodes                machines, their GPUs, and where each model may run
//	PUT    /api/nodes/models/{model} {"machines": ["pc2", "local"]}, [] = back to the config
//	PUT    /api/nodes/{name}         {"enabled": false} switches a node off (its models unload)
//	DELETE /api/nodes/{name}         forget a node until its next heartbeat
//	GET    /api/nodes/files          every node's model files, for the Models page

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
	s.nodeFilesChanged()
	if !known && len(eachMachineModels(&s.cfg, nodes.Default.Prefs())) > 0 {
		// a machine to put "Both PCs" copies on: they are made at load
		s.proxylog.Infof("nodes: %s is new; reloading so models set to Both PCs get a copy there", info.Name)
		go requestReload()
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
	SizeGiB    float64  `json:"size_gib"`
	RPC        []string `json:"rpc"`                  // rpc workers it also uses (pool.rpc.models)
	RunningOn  []string `json:"running_on,omitempty"` // Both PCs: the machines its copies run on now
}

type nodesView struct {
	Enabled   bool                    `json:"enabled"`    // a node token is set
	Placement bool                    `json:"placement"`  // the pool places models on cards
	PicksSave bool                    `json:"picks_save"` // picks survive a restart
	Local     []router.PoolCardStatus `json:"local"`
	Nodes     []nodeView              `json:"nodes"`
	Models    []nodeModel             `json:"models"`
	RPC       []rpcWorkerView         `json:"rpc"`
}

type nodeView struct {
	nodes.Node
	Cards []router.PoolCardStatus `json:"cards"`
}

func (s *Server) handleAPINodes(w http.ResponseWriter, r *http.Request) {
	pc := s.cfg.Routing.Router.Settings.Pool
	view := nodesView{Enabled: nodes.Default.Token() != "", PicksSave: pc.Nodes.PrefsFile != "",
		Local: []router.PoolCardStatus{}, Nodes: []nodeView{}, Models: []nodeModel{}, RPC: []rpcWorkerView{}}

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
	// a "Both PCs" model's copies are listed under the model, by machine
	copiesOn := map[string][]string{}
	for _, m := range st.Models {
		if base, machine, ok := eachCopyOf(m.ID); ok && m.State != "stopped" {
			copiesOn[base] = append(copiesOn[base], machine)
		}
	}
	for _, m := range st.Models {
		if isGeneratedCopy(m.ID) {
			continue
		}
		nm := nodeModel{ID: m.ID, Configured: s.cfg.MachinesForModel(m.ID), Pick: picks[m.ID], State: m.State,
			Cards: m.Cards, SizeGiB: m.SizeGiB, FileOn: []string{}, RPC: pc.RPC.Models[m.ID]}
		if nm.RPC == nil {
			nm.RPC = []string{}
		}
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
		if on := copiesOn[m.ID]; len(on) > 0 {
			sort.Strings(on)
			nm.RunningOn = on
			nm.Machine = strings.Join(on, ", ")
			nm.State = "ready"
		}
		view.Models = append(view.Models, nm)
	}
	if w := s.rpcWorkers(all); w != nil {
		view.RPC = w
	}
	writeJSON(w, http.StatusOK, view)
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
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if isGeneratedCopy(model) {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": model + " is a copy Argos made; set the model it belongs to"})
		return
	}
	wasEach := nodes.IsEach(nodes.Default.Pref(model))
	if err := nodes.Default.SetPref(model, body.Machines); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	pick := nodes.Default.Pref(model)
	if nodes.IsEach(pick) != wasEach {
		// the copies on each machine are made when the config loads
		s.proxylog.Infof("nodes: %s %s; reloading the config", model, map[bool]string{true: "runs on every machine", false: "no longer runs on every machine"}[nodes.IsEach(pick)])
		go requestReload()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model, "pick": pick,
			"note": "Argos reloads its config to make the copies; a model that is running restarts"})
		return
	}
	if len(pick) == 0 {
		s.proxylog.Infof("nodes: %s follows the config again (%s)", model, strings.Join(s.cfg.MachinesForModel(model), ", "))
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
	s.nodeFilesChanged() // the models only it had leave the list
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

// nodeFileView is one model file on a node.
type nodeFileView struct {
	Node   string `json:"node"`
	Path   string `json:"path"` // relative to the node's models folder
	Bytes  int64  `json:"bytes"`
	Online bool   `json:"online"`
}

// handleAPINodeFiles lists the model files every known node has, so the
// Models page can show which PCs have a model and list the ones only a node
// has.
func (s *Server) handleAPINodeFiles(w http.ResponseWriter, r *http.Request) {
	out := []nodeFileView{}
	for _, n := range nodes.Default.List() {
		for _, f := range n.Files {
			out = append(out, nodeFileView{Node: n.Name, Path: f.Path, Bytes: f.Bytes, Online: n.Online && !n.Disabled})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": out, "enabled": nodes.Default.Token() != ""})
}
