package server

import (
	"slices"
	"sort"
	"strings"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
)

// "Both PCs": a model whose machines are "each" (picked as Runs on -> Both
// PCs, or nodes.models: [each]) runs as one copy per machine behind its one
// name. The copies are <model>--on-<machine>, each held to its machine, and a
// spillover selector at the model's id fills the first copy to its --parallel
// before starting the next. It is the multi_model idea across machines
// instead of across this machine's cards.

// eachCopySuffix starts the id of a copy: <model>--on-<machine>.
const eachCopySuffix = "--on-"

// RequestReload, when set (by main), reloads the config. Picking "each" or a
// new node connecting changes the copies, which are made at load.
var RequestReload func()

func requestReload() {
	if RequestReload != nil {
		RequestReload()
	}
}

// eachMachineModels is the models that run on every machine: picked so, or
// listed so in pool.nodes.models. Generated copies are never among them.
func eachMachineModels(cfg *config.Config, picks map[string][]string) []string {
	var out []string
	for id := range cfg.Models {
		if isGeneratedCopy(id) {
			continue
		}
		list := picks[id]
		if len(list) == 0 {
			list = cfg.Routing.Router.Settings.Pool.Nodes.Models[id]
		}
		if nodes.IsEach(list) {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

// eachMachines is this machine and every node Argos knows, in name order.
func eachMachines(known []nodes.Node) []string {
	out := []string{nodes.Local}
	for _, n := range known {
		if !slices.Contains(out, n.Name) {
			out = append(out, n.Name)
		}
	}
	sort.Strings(out[1:])
	return out
}

// applyEachMachine expands every "each" model into one copy per machine. With
// no node known yet (Argos just started) there is nothing to spread over: the
// model runs here as usual, and the first node to connect reloads the config
// (see nodesapi.go). It only runs with the pool, the router that places
// models on machines, and leaves multi_model models to their own expansion.
func applyEachMachine(cfg *config.Config, picks map[string][]string, modes map[string]string, known []nodes.Node) {
	if cfg.Routing.Router.Use != "pool" {
		return
	}
	ids := eachMachineModels(cfg, picks)
	machines := eachMachines(known)
	if len(ids) == 0 || len(machines) < 2 {
		return
	}
	pool := &cfg.Routing.Router.Settings.Pool
	if pool.Nodes.Models == nil {
		pool.Nodes.Models = map[string][]string{}
	}
	nextPort := nextPortAfter(cfg)
	for _, id := range ids {
		if modes[id] == ModeMultiModel {
			continue
		}
		base := cfg.Models[id]
		parallel := max(parallelFromCmd(base.Cmd), 1)
		targets := make([]string, 0, len(machines))
		for _, m := range machines {
			copyID := id + eachCopySuffix + m
			cp := base
			if nextPort > 0 {
				cp = retargetPort(cp, nextPort)
				nextPort++
			}
			cp.Unlisted = true
			cp.Aliases = nil
			cfg.Models[copyID] = cp
			pool.Nodes.Models[copyID] = []string{m}
			targets = append(targets, copyID)
		}
		ensureSelectors(cfg)
		cfg.Selectors[id] = config.SelectorConfig{
			Strategy:    config.SelectorStrategySpillover,
			Targets:     targets,
			Settings:    config.SelectorSettings{Spillover: parallel},
			Name:        base.Name,
			Description: base.Description,
			Metadata:    base.Metadata,
		}
	}
}

// eachCopyOf is the model an "each" copy belongs to and the machine it is
// held to; ok is false for any other id.
func eachCopyOf(id string) (model, machine string, ok bool) {
	i := strings.LastIndex(id, eachCopySuffix)
	if i <= 0 {
		return "", "", false
	}
	m := id[i+len(eachCopySuffix):]
	if m != nodes.Local && !nodes.ValidName(m) {
		return "", "", false
	}
	return id[:i], m, true
}
