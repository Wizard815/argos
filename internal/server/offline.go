package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/router"
)

// Taking a node or a GPU offline: nothing Argos starts may use it. Requests
// go to another machine or selector target when there is one, and are refused
// with the reason when there is not. See internal/router/pool_offline.go.

// offlineWhy says why model cannot start while something is offline, "" when
// it can.
func (s *Server) offlineWhy(model string) string {
	// a blocked model is refused the same way, and selectors pass over it
	if why := s.blockedWhy(model); why != "" {
		return why
	}
	if g, ok := s.local.(router.OfflineGuard); ok {
		return g.OfflineWhy(model)
	}
	return ""
}

// launchGuard is the process.LaunchGuard: whatever asked for the model (a
// request, preload, a page's Load button), it does not start on something
// offline.
func (s *Server) launchGuard(modelID string, argv, _ []string) error {
	if why := s.blockedWhy(modelID); why != "" {
		return errors.New(why)
	}
	if g, ok := s.local.(router.OfflineGuard); ok {
		if why := g.OfflineLaunch(modelID, argv); why != "" {
			return errors.New(why)
		}
	}
	return nil
}

// withoutOfflineTargets leaves out the targets that cannot start. When none
// can, the selector is unchanged and the request is refused with the first
// target's reason.
func (s *Server) withoutOfflineTargets(sel config.SelectorConfig) config.SelectorConfig {
	var left []string
	for _, t := range sel.Targets {
		id, ok := s.cfg.RealModelName(t)
		if !ok {
			id = t
		}
		if s.offlineWhy(id) == "" {
			left = append(left, t)
		}
	}
	if len(left) > 0 {
		sel.Targets = left
	}
	return sel
}

// unlinkedLaunchers is the remote-llama backends that match no node by name
// and no pool.nodes.launchers entry, with the models that start on them.
func (s *Server) unlinkedLaunchers() map[string][]string {
	g, ok := s.local.(router.OfflineGuard)
	if !ok {
		return nil
	}
	linked := map[string]bool{}
	for _, n := range nodes.Default.List() {
		linked[n.Name] = true
	}
	for _, bs := range s.cfg.Routing.Router.Settings.Pool.Nodes.Launchers {
		for _, b := range bs {
			linked[strings.ToLower(b)] = true
		}
	}
	out := map[string][]string{}
	for model, b := range g.Launchers() {
		if !linked[b] {
			out[b] = append(out[b], model)
		}
	}
	for b := range out {
		sort.Strings(out[b])
	}
	return out
}

// knownTarget reports whether t is a connected node, one of its GPUs, or a
// GPU of this machine. A typo must not look like a GPU that is now safe.
func (s *Server) knownTarget(t string) bool {
	if nodes.IsLocalCard(t) {
		reporter, ok := s.local.(router.PoolReporter)
		return ok && slices.ContainsFunc(s.poolStatus(reporter).Cards, func(c router.PoolCardStatus) bool { return c.ID == t })
	}
	name, gpu, isCard := strings.Cut(t, ":")
	n, ok := nodes.Default.Get(name)
	if !ok || !isCard {
		return ok
	}
	return slices.ContainsFunc(n.GPUs, func(g nodes.GPU) bool { return g.ID == gpu })
}

// handleAPINodeOffline takes a node or GPU offline, or puts it back.
func (s *Server) handleAPINodeOffline(w http.ResponseWriter, r *http.Request) {
	bad := func(code int, msg string) {
		writeJSON(w, code, map[string]any{"ok": false, "error": msg})
	}
	var body struct {
		Target  string `json:"target"`
		Offline *bool  `json:"offline"`
		Note    string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Offline == nil {
		bad(http.StatusBadRequest, `send {"target": "pc2" or "pc2:0" or "0", "offline": true or false}`)
		return
	}
	body.Target = strings.TrimSpace(body.Target)
	if !nodes.ValidTarget(body.Target) {
		bad(http.StatusBadRequest, "not a node or GPU: "+body.Target)
		return
	}
	guard, ok := s.local.(router.OfflineGuard)
	if !ok {
		bad(http.StatusConflict, "only the pool router can take a GPU offline (routing.router.use: pool)")
		return
	}
	if *body.Offline && !s.knownTarget(body.Target) {
		bad(http.StatusNotFound, "no connected node or GPU named "+body.Target)
		return
	}
	// an error here is only about saving: the change is in force already, so
	// carry on and unload what runs there
	saveErr := nodes.Default.SetOffline(body.Target, *body.Offline, body.Note)
	saved := saveErr == nil && s.cfg.Routing.Router.Settings.Pool.Nodes.PrefsFile != ""

	unloaded, blocked := []string{}, []string{}
	if *body.Offline {
		var running []string
		for id := range s.local.RunningModels() {
			running = append(running, id)
		}
		if ids := guard.OnOffline(running); len(ids) > 0 {
			unloaded = ids
			s.local.Unload(0, ids...)
		}
		s.proxylog.Infof("nodes: %s taken offline; unloaded %d model(s) there", body.Target, len(unloaded))
	} else {
		s.proxylog.Infof("nodes: %s is back online", body.Target)
		if !nodes.IsLocalCard(body.Target) {
			name, _, _ := strings.Cut(body.Target, ":")
			s.sendHome(name)
		}
	}
	for id := range s.cfg.Models {
		if guard.OfflineWhy(id) != "" {
			blocked = append(blocked, id)
		}
	}
	sort.Strings(blocked)
	out := map[string]any{"ok": true, "target": body.Target, "offline": *body.Offline,
		"unloaded": unloaded, "blocked": blocked, "saved": saved, "unlinked_launchers": s.unlinkedLaunchers()}
	if saveErr != nil {
		out["save_error"] = saveErr.Error()
		s.proxylog.Warnf("nodes: %s: could not save the change, it lasts until Argos restarts: %v", body.Target, saveErr)
	}
	writeJSON(w, http.StatusOK, out)
}
