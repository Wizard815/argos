package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"sync"

	"github.com/Wizard815/Argos/internal/chain"
	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/Wizard815/Argos/internal/swaputil"
)

type selectorContextKey struct{}

func withSelectorContext(r *http.Request, selectorID string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), selectorContextKey{}, selectorID))
}

func selectorFromContext(ctx context.Context) string {
	selectorID, _ := ctx.Value(selectorContextKey{}).(string)
	return selectorID
}

type spilloverTarget struct {
	target  string
	modelID string
}

type selectorSpilloverState struct {
	mu        sync.Mutex
	spillover int
	targets   []spilloverTarget
	inflight  map[string]int
	rr        uint64
}

type selectorSpilloverTracker struct {
	states map[string]*selectorSpilloverState
	// skip leaves out a copy that cannot run now (one whose machine is off
	// or gone, for a model spread over several machines); nil skips none.
	skip func(modelID string) bool
	// last marks a copy that would only refuse the request (stopped after
	// crashes, or blocked): it is picked when there is no other, so the caller
	// still gets the reason. nil marks none.
	last func(modelID string) bool
}

func newSelectorSpilloverTracker(cfg config.Config) *selectorSpilloverTracker {
	tracker := &selectorSpilloverTracker{states: make(map[string]*selectorSpilloverState)}
	for selectorID, selector := range cfg.Selectors {
		if selector.Strategy != config.SelectorStrategySpillover {
			continue
		}
		state := &selectorSpilloverState{
			spillover: selector.Settings.Spillover,
			targets:   make([]spilloverTarget, 0, len(selector.Targets)),
			inflight:  make(map[string]int, len(selector.Targets)),
		}
		for _, target := range selector.Targets {
			modelID, _ := cfg.RealModelName(target)
			state.targets = append(state.targets, spilloverTarget{
				target:  target,
				modelID: modelID,
			})
		}
		tracker.states[selectorID] = state
	}
	return tracker
}

func (t *selectorSpilloverTracker) release(selectorID, target string) {
	if t == nil {
		return
	}
	state := t.states[selectorID]
	if state == nil {
		return
	}
	state.mu.Lock()
	for _, candidate := range state.targets {
		if candidate.target == target && state.inflight[candidate.modelID] > 0 {
			state.inflight[candidate.modelID]--
			break
		}
	}
	state.mu.Unlock()
}

// take counts one more request on target, for a retry that moves there.
func (t *selectorSpilloverTracker) take(selectorID, target string) {
	state := t.states[selectorID]
	if state == nil {
		return
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	for _, candidate := range state.targets {
		if candidate.target == target {
			state.reserve(candidate)
			return
		}
	}
}

// refusedWhy says why a request for id would be turned away without starting
// it, "" when it would not: it is blocked by hand, or stopped after crashes.
func (s *Server) refusedWhy(id string) string {
	if why := s.blockedWhy(id); why != "" {
		return why
	}
	if cr, blocked := router.Crashes.Blocked(id); blocked {
		return fmt.Sprintf("%s crashed %d times", id, cr.Recent)
	}
	return ""
}

// withoutRefusedTargets drops the targets that would turn a request away,
// unless that leaves none.
func (s *Server) withoutRefusedTargets(sel config.SelectorConfig) config.SelectorConfig {
	var left []string
	for _, t := range sel.Targets {
		if s.refusedWhy(s.modelID(t)) == "" {
			left = append(left, t)
		}
	}
	if len(left) > 0 {
		sel.Targets = left
	}
	return sel
}

// retryOrder is first, then the other copies that could take its request if it
// fails: not ones that would refuse it, and recent failures last.
func (s *Server) retryOrder(f *failoverTracker, first string, targets []string) []string {
	order := []string{first}
	for _, t := range s.failoverOrder(f, targets) {
		id := s.modelID(t)
		if id != s.modelID(first) && s.refusedWhy(id) == "" && !s.spreadCopyDown(id) {
			order = append(order, t)
		}
	}
	return order
}

// CreateSelectorMiddleware resolves selector model IDs after profile rewrites
// and before the normal request context, filters, routing, and metrics pipeline.
func CreateSelectorMiddleware(s *Server) chain.Middleware {
	spillovers := newSelectorSpilloverTracker(s.cfg)
	spillovers.skip = func(id string) bool { return s.spreadCopyDown(id) || s.offlineWhy(id) != "" }
	spillovers.last = func(id string) bool { return s.refusedWhy(id) != "" }
	failovers := newFailoverTracker()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(s.cfg.Selectors) == 0 {
				next.ServeHTTP(w, r)
				return
			}

			model, err := swaputil.ExtractModel(r)
			if err != nil || model == "" {
				next.ServeHTTP(w, r)
				return
			}
			selector, found := s.cfg.Selectors[model]
			if !found {
				next.ServeHTTP(w, r)
				return
			}

			// a target that what is offline leaves nowhere to run is passed over
			selector = s.withoutOfflineTargets(selector)
			if selector.Strategy == config.SelectorStrategyWarm {
				selector = s.withoutRefusedTargets(selector)
			}

			var target string
			var moved func(to string)
			var order []string // the targets to try, in turn
			switch selector.Strategy {
			case config.SelectorStrategyPin:
				target, err = strategyPin(selector)
			case config.SelectorStrategyWarm:
				target, err = strategyWarm(s.cfg, selector, s.local.RunningModels())
				if err == nil {
					order = s.retryOrder(failovers, target, selector.Targets)
				}
			case config.SelectorStrategySpillover:
				// a conversation goes back to the copy that has its turns cached
				var key uint64
				if r.Method == http.MethodPost && s.affinity != nil {
					if body, rerr := io.ReadAll(r.Body); rerr == nil {
						r.Body = io.NopCloser(bytes.NewReader(body))
						key = conversationKey(body)
					}
				}
				prefer := ""
				if key != 0 {
					prefer = s.affinity.copyFor(model, key)
				}
				target, err = strategySpillover(model, spillovers, s.local.RunningModels(), prefer)
				if err == nil {
					order = s.retryOrder(failovers, target, selector.Targets)
					if key != 0 {
						s.affinity.rememberCopy(model, key, s.modelID(target))
					}
				}
				// a retry moves the request's place, and its conversation, to
				// the copy that takes it
				moved = func(to string) {
					spillovers.release(model, target)
					spillovers.take(model, to)
					target = to
					if key != 0 {
						s.affinity.rememberCopy(model, key, s.modelID(to))
					}
				}
			case config.SelectorStrategyFailover:
				if len(selector.Targets) == 0 {
					err = fmt.Errorf("selector has no targets")
				} else {
					order = s.failoverOrder(failovers, selector.Targets)
					target = order[0]
				}
			default:
				err = fmt.Errorf("unknown selector strategy %q", selector.Strategy)
			}
			if err != nil {
				swaputil.SendResponse(w, r, http.StatusServiceUnavailable, err.Error())
				return
			}

			updated, err := swaputil.ReplaceRequestModel(r, model, target)
			if err != nil {
				if selector.Strategy == config.SelectorStrategySpillover {
					spillovers.release(model, target)
				}
				swaputil.SendResponse(w, r, http.StatusBadRequest, err.Error())
				return
			}

			s.proxylog.Debugf("selector: id=%s target=%s", model, target)

			if selector.Strategy == config.SelectorStrategySpillover {
				modelConfig, _, local := s.cfg.FindConfig(target)
				if local && modelConfig.Compat.IgnoreWebsockets && swaputil.IsWebSocketUpgrade(updated) {
					// strategySpillover reserves while choosing. Release immediately
					// so a long-lived ignored websocket does not affect later choices.
					spillovers.release(model, target)
				} else {
					defer func() { spillovers.release(model, target) }() // the copy it ended on
				}
			}
			if len(order) > 1 && !swaputil.IsWebSocketUpgrade(updated) {
				s.serveFailover(failovers, next, w, updated, model, order, moved)
				return
			}
			next.ServeHTTP(w, withSelectorContext(updated, model))
		})
	}
}

func strategyPin(selector config.SelectorConfig) (string, error) {
	if len(selector.Targets) == 0 {
		return "", fmt.Errorf("selector has no targets")
	}
	return selector.Targets[0], nil
}

func strategyWarm(cfg config.Config, selector config.SelectorConfig, running map[string]process.ProcessState) (string, error) {
	if len(selector.Targets) == 0 {
		return "", fmt.Errorf("selector has no targets")
	}

	for _, target := range selector.Targets {
		modelID, _ := cfg.RealModelName(target)
		if running[modelID] == process.StateReady {
			return target, nil
		}
	}
	for _, target := range selector.Targets {
		modelID, _ := cfg.RealModelName(target)
		if running[modelID] == process.StateStarting {
			return target, nil
		}
	}
	return selector.Targets[0], nil
}

// prefer is the model id of the copy a conversation used last ("" for none):
// it gets the request while it is up and has room.
func strategySpillover(selectorID string, tracker *selectorSpilloverTracker, running map[string]process.ProcessState, prefer string) (string, error) {
	if tracker == nil || tracker.states[selectorID] == nil {
		return "", fmt.Errorf("spillover selector %q is not configured", selectorID)
	}
	state := tracker.states[selectorID]
	state.mu.Lock()
	defer state.mu.Unlock()

	active := make([]spilloverTarget, 0, len(state.targets))
	cold := make([]spilloverTarget, 0, len(state.targets))
	var refusing []spilloverTarget
	for _, target := range state.targets {
		if tracker.skip != nil && tracker.skip(target.modelID) {
			continue
		}
		if tracker.last != nil && tracker.last(target.modelID) && running[target.modelID] != process.StateReady {
			refusing = append(refusing, target)
			continue
		}
		processState, runningNow := running[target.modelID]
		switch {
		case processState == process.StateStopping || processState == process.StateShutdown:
			continue
		case processState == process.StateReady || processState == process.StateStarting:
			active = append(active, target)
		case state.inflight[target.modelID] > 0:
			active = append(active, target)
		case !runningNow || processState == process.StateStopped:
			cold = append(cold, target)
		}
	}

	if prefer != "" {
		for _, target := range active {
			if target.modelID == prefer && state.inflight[target.modelID] < state.spillover {
				return state.reserve(target), nil
			}
		}
	}

	if len(active) == 0 {
		if len(cold) == 0 {
			if len(refusing) > 0 {
				return state.reserve(refusing[0]), nil
			}
			return "", fmt.Errorf("selector %q has no available spillover targets", selectorID)
		}
		return state.reserve(cold[0]), nil
	}

	minimum := state.minimum(active)
	if minimum < state.spillover {
		return state.reserveLeastBusy(active), nil
	}
	if len(cold) > 0 {
		return state.reserve(cold[0]), nil
	}
	return state.reserveLeastBusy(active), nil
}

func (s *selectorSpilloverState) reserve(target spilloverTarget) string {
	s.inflight[target.modelID]++
	return target.target
}

func (s *selectorSpilloverState) reserveLeastBusy(targets []spilloverTarget) string {
	minimum := s.minimum(targets)
	tied := make([]spilloverTarget, 0, len(targets))
	for _, target := range targets {
		if s.inflight[target.modelID] == minimum {
			tied = append(tied, target)
		}
	}
	target := tied[s.rr%uint64(len(tied))]
	s.rr++
	return s.reserve(target)
}

func (s *selectorSpilloverState) minimum(targets []spilloverTarget) int {
	minimum := -1
	for _, target := range targets {
		if count := s.inflight[target.modelID]; minimum < 0 || count < minimum {
			minimum = count
		}
	}
	return minimum
}
