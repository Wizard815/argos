package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"

	"github.com/Wizard815/Argos/internal/config"

	"github.com/Wizard815/Argos/internal/router"
)

// handleAPIPool reports the pool router's live state: per-card use, where each
// model runs, and what is queued or loading. Other routers report only that the
// pool is not in use.
func (s *Server) handleAPIPool(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reporter, ok := s.local.(router.PoolReporter)
	if !ok {
		json.NewEncoder(w).Encode(map[string]any{"router": s.cfg.Routing.Router.Use, "enabled": false})
		return
	}
	json.NewEncoder(w).Encode(s.poolStatus(reporter))
}

// poolStatus is the router's view with the requests in flight counted by the
// server too. The router answers through its run loop and gives up after two
// seconds while that loop is busy (a model loading), reporting nothing in
// flight; the server's own tracker always knows the requests it is serving.
func (s *Server) poolStatus(reporter router.PoolReporter) router.PoolStatus {
	st := reporter.PoolStatus()
	counts := map[string]int{}
	for _, r := range s.inflight.Current().Requests {
		counts[r.Model]++
	}
	af := s.cfg.Routing.Router.Settings.Pool.AnswerFirst
	for i := range st.Models {
		if n := counts[st.Models[i].ID]; n > st.Models[i].InFlight {
			st.Models[i].InFlight = n
		}
		st.Models[i].AnswerFirst = af.Applies(st.Models[i].ID)
		st.Models[i].OneAtATime = s.cfg.Routing.Router.Settings.Pool.OneAtATimeFor(st.Models[i].ID)
		s.pendingMu.Lock()
		if since, ok := s.updatePending[st.Models[i].ID]; ok {
			t := since
			st.Models[i].UpdatePending = &t
		}
		s.pendingMu.Unlock()
	}
	return st
}

// handleAPIClearCrashes forgets a model's crashes, so requests start it again:
// Schedule -> Live calls it before loading a model by hand.
func (s *Server) handleAPIClearCrashes(w http.ResponseWriter, r *http.Request) {
	router.Crashes.Clear(r.PathValue("model"))
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"msg": "ok"})
}

// BusyChangedModels lists the running models whose settings differ in next
// (or that next drops) and that are busy: a request in flight through Argos,
// or a slot of theirs working according to their log. A reload would stop
// them mid-request.
func (s *Server) BusyChangedModels(next config.Config) []string {
	counts := map[string]int{}
	for _, r := range s.inflight.Current().Requests {
		counts[r.Model]++
	}
	var busy []string
	for id := range s.RunningModels() {
		was, hadOld := s.cfg.Models[id]
		now, hasNew := next.Models[id]
		if hadOld && hasNew && config.ModelConfigEqual(was, now) {
			continue
		}
		if counts[id] > 0 || len(router.Prefills.Slots(id)) > 0 {
			busy = append(busy, id)
		}
	}
	sort.Strings(busy)
	return busy
}

// SetUpdatePending marks models whose new settings wait for them to finish
// their requests, for the UI.
func (s *Server) SetUpdatePending(ids []string, since time.Time) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	s.updatePending = map[string]time.Time{}
	for _, id := range ids {
		s.updatePending[id] = since
	}
}

// handleAPIPoolSimulate runs request/finish/wait/unload steps through a copy of
// the pool router (the same placement and eviction as a real swap) and returns
// what each step did. Nothing is loaded. Body: {"steps": [...], "overrides": {...}}.
func (s *Server) handleAPIPoolSimulate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	pool, ok := s.local.(router.Simulator)
	if !ok {
		w.WriteHeader(http.StatusConflict)
		json.NewEncoder(w).Encode(map[string]string{"error": "the pool router is not in use"})
		return
	}
	var body struct {
		Steps     []router.SimStep    `json:"steps"`
		Overrides router.SimOverrides `json:"overrides"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": "bad body: " + err.Error()})
		return
	}
	res, err := pool.Simulate(body.Steps, body.Overrides)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"results": res})
}
