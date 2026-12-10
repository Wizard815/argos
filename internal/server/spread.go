package server

import (
	"fmt"
	"sort"
	"strings"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
)

// applySpread runs each spread model (picked on the Cluster page or in a
// profile's Runs on) as one copy per machine, fronted by a spillover selector
// like multi_model's per-card copies: requests fill the first machine's copy
// up to its --parallel, then go to the next, a conversation goes back to the
// copy that has its turns cached, and a copy that is stopping or down is
// skipped. Each copy may only run on its own machine.
//
// The copies are named <model>--mm<N> in the order of the pick, so they are
// handled everywhere as generated copies (unlisted, logs merged, not profile
// labels). A model in multi_model mode keeps its per-card copies instead.
func applySpread(cfg *config.Config, modes map[string]string, spread map[string][]string) {
	ids := make([]string, 0, len(spread))
	for id := range spread {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	pc := &cfg.Routing.Router.Settings.Pool
	for _, modelID := range ids {
		machines := spread[modelID]
		base, ok := cfg.Models[modelID]
		if !ok || len(machines) < 2 || modes[modelID] == ModeMultiModel || strings.TrimSpace(base.Cmd) == "" {
			continue
		}
		parallel := parallelFromCmd(base.Cmd)
		if parallel < 1 {
			parallel = 1
		}
		if pc.Nodes.Models == nil {
			pc.Nodes.Models = map[string][]string{}
		}
		nextPort := nextPortAfter(cfg)
		targets := make([]string, 0, len(machines))
		for i, machine := range machines {
			copyID := fmt.Sprintf("%s--mm%d", modelID, i)
			cp := base
			if nextPort > 0 {
				cp = retargetPort(cp, nextPort)
				nextPort++
			}
			cp.Unlisted = true
			cp.Aliases = nil
			cfg.Models[copyID] = cp
			pc.Nodes.Models[copyID] = []string{machine}
			targets = append(targets, copyID)
		}
		removeFromGroups(cfg, targets...)
		addToGroup(cfg, multiModelGroupID, targets...)
		ensureSelectors(cfg)
		cfg.Selectors[modelID] = config.SelectorConfig{
			Strategy:    config.SelectorStrategySpillover,
			Targets:     targets,
			Settings:    config.SelectorSettings{Spillover: parallel},
			Name:        base.Name,
			Description: base.Description,
			Metadata:    base.Metadata,
		}
	}
}

// spreadCopyMachine is the machine a spread copy runs on, "" for an id that
// is not one.
func spreadCopyMachine(cfg config.Config, id string) string {
	if !isGeneratedCopy(id) {
		return ""
	}
	if m := cfg.Routing.Router.Settings.Pool.Nodes.Models[id]; len(m) == 1 {
		return m[0]
	}
	return ""
}

// spreadCopyDown reports whether id is a spread copy for a node that is
// offline or switched off: requests go to the other copies instead of the
// pool starting this one on another machine.
func (s *Server) spreadCopyDown(id string) bool {
	m := spreadCopyMachine(s.cfg, id)
	return m != "" && m != nodes.Local && nodes.Default.URL(m) == ""
}

// SetReloader gives the server the function that reloads Argos's config.
func (s *Server) SetReloader(f func()) { s.reload = f }
