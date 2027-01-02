package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/Wizard815/Argos/internal/event"
	"github.com/Wizard815/Argos/internal/swaputil"
)

// Blocking a model: nothing may load it until it is unblocked. A request, a
// preload, a page's Load button and a schedule are all refused with the reason,
// before anything is unloaded to make room. The list is kept in the model
// toggles file, so it survives a reload and a restart.

// blockedWhy says why model may not load, "" when it may.
func (s *Server) blockedWhy(model string) string {
	id := multiModelCopyPattern.ReplaceAllString(model, "")
	s.blockedMu.RLock()
	defer s.blockedMu.RUnlock()
	if !s.blocked[id] {
		return ""
	}
	return id + " is blocked: it will not load until you press Unblock on the Schedule page."
}

func (s *Server) blockedIDs() []string {
	s.blockedMu.RLock()
	defer s.blockedMu.RUnlock()
	out := make([]string, 0, len(s.blocked))
	for id := range s.blocked {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (s *Server) restoreBlocked() {
	if s.cfg.ModelTogglesFile == "" {
		return
	}
	togglesFileMu.Lock()
	ids := readTogglesFile(s.cfg.ModelTogglesFile).Blocked
	togglesFileMu.Unlock()
	s.blockedMu.Lock()
	defer s.blockedMu.Unlock()
	s.blocked = map[string]bool{}
	for _, id := range ids {
		s.blocked[id] = true
	}
	if len(ids) > 0 {
		s.proxylog.Infof("blocked models: %s", strings.Join(ids, ", "))
	}
}

// handleAPIModelBlocked lists the blocked models, or blocks and unblocks one.
// Blocking also unloads it.
//
//	GET /api/blocked
//	PUT /api/blocked/{model}   body {"blocked": true|false}
func (s *Server) handleAPIModelBlocked(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	fail := func(code int, msg string) {
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": msg})
	}
	if r.Method == http.MethodGet {
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "blocked": s.blockedIDs(), "enabled": s.cfg.ModelTogglesFile != ""})
		return
	}
	if s.cfg.ModelTogglesFile == "" {
		fail(http.StatusServiceUnavailable, "modelTogglesFile is not configured")
		return
	}
	name := strings.TrimPrefix(r.PathValue("model"), "/")
	var body struct {
		Blocked *bool `json:"blocked"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Blocked == nil {
		fail(http.StatusBadRequest, `send {"blocked": true} or {"blocked": false}`)
		return
	}
	id, found := s.cfg.RealModelName(name)
	if !found {
		// a model that has left the config can still be taken off the list
		if *body.Blocked || !slices.Contains(s.blockedIDs(), name) {
			fail(http.StatusNotFound, "model not found")
			return
		}
		id = name
	}

	s.blockedMu.Lock()
	if s.blocked == nil {
		s.blocked = map[string]bool{}
	}
	was := s.blocked[id]
	if *body.Blocked {
		s.blocked[id] = true
	} else {
		delete(s.blocked, id)
	}
	s.blockedMu.Unlock()

	togglesFileMu.Lock()
	tf := readTogglesFile(s.cfg.ModelTogglesFile)
	tf.Blocked = s.blockedIDs()
	err := writeTogglesFile(s.cfg.ModelTogglesFile, tf)
	togglesFileMu.Unlock()
	if err != nil {
		s.blockedMu.Lock()
		if was {
			s.blocked[id] = true
		} else {
			delete(s.blocked, id)
		}
		s.blockedMu.Unlock()
		fail(http.StatusInternalServerError, err.Error())
		return
	}

	if *body.Blocked {
		var running []string
		for m := range s.local.RunningModels() {
			if multiModelCopyPattern.ReplaceAllString(m, "") == id {
				running = append(running, m)
			}
		}
		if len(running) > 0 { // Unload with no names would unload everything
			s.local.Unload(0, running...)
		}
	}
	s.proxylog.Infof("model %s: blocked=%v", id, *body.Blocked)
	event.Emit(swaputil.ConfigFileChangedEvent{State: swaputil.ReloadingStateEnd})
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "model": id, "blocked": *body.Blocked})
}
