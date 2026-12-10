package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Wizard815/Argos/internal/modelscan"
	"github.com/Wizard815/Argos/internal/nodes"
)

// NodeModelsFile is the fragment, next to modelScan.outputFile, that holds the
// models only GPU nodes have the files of.
const NodeModelsFile = "modelscan-nodes.yaml"

// nodeFilesSeen is the node files the fragment was last made from, so a
// heartbeat (every 5 seconds per node) only rescans when they change. Process
// wide, like the node registry: a reload must not rescan.
var nodeFilesSeen struct {
	sync.Mutex
	sig string
}

// nodeFiles is every known node's model files, and a signature of them.
func nodeFiles() ([]modelscan.NodeFile, string) {
	var files []modelscan.NodeFile
	var keys []string
	for _, n := range nodes.Default.List() {
		for _, f := range n.Files {
			files = append(files, modelscan.NodeFile{Node: n.Name, Path: f.Path})
			keys = append(keys, n.Name+"\x00"+f.Path)
		}
	}
	sort.Strings(keys)
	return files, strings.Join(keys, "\n")
}

// writeNodeModels writes the models only GPU nodes have (see
// modelscan.ScanNodes), with the pool router and model scan on. local is the
// ids the scan found on this machine. A machine that never had a node gets
// no file; a forgotten node's models leave it when another node reports.
func (s *Server) writeNodeModels(primary modelscan.Options, local []string) (bool, error) {
	if !s.cfg.ModelScan.Enabled || s.cfg.Routing.Router.Use != "pool" || primary.OutputPath == "" {
		return false, nil
	}
	if len(nodes.Default.List()) == 0 {
		// Argos just started and no node has reported yet: keep what the
		// last run wrote, rather than drop those models until they connect
		return false, nil
	}
	files, sig := nodeFiles()
	path := filepath.Join(filepath.Dir(primary.OutputPath), NodeModelsFile)
	if len(files) == 0 {
		if _, err := os.Stat(path); err != nil {
			return false, nil
		}
	}
	data, _, err := modelscan.ScanNodes(primary, local, files)
	if err != nil {
		return false, err
	}
	nodeFilesSeen.Lock()
	nodeFilesSeen.sig = sig
	nodeFilesSeen.Unlock()
	return modelscan.WriteIfChanged(path, data)
}

// nodeFilesChanged starts a scan when a node's model files differ from the
// ones the fragment was made from: a model only that node has appears (or
// goes) in the model list.
func (s *Server) nodeFilesChanged() {
	if !s.cfg.ModelScan.Enabled || s.cfg.Routing.Router.Use != "pool" {
		return
	}
	_, sig := nodeFiles()
	nodeFilesSeen.Lock()
	same := sig == nodeFilesSeen.sig
	nodeFilesSeen.Unlock()
	if !same {
		s.triggerBackgroundModelScan()
	}
}

// runModelScan executes a directory scan per s.cfg.ModelScan and writes the
// generated models fragment if its content changed. It is a no-op (ok=true,
// wrote=false, count=0) when ModelScan.Enabled is false, so callers can call
// it unconditionally.
//
// A write does not reload this Server — it relies on the existing
// -watch-config file watcher (internal/config, wired in argos.go) to
// notice the change and hot-reload, same as any other hand edit to a file
// under -config-dir. Without -watch-config, writes here still happen but
// nothing picks them up until the process is restarted or another reload
// trigger (e.g. SIGHUP) fires.
func (s *Server) runModelScan() (wrote bool, count int, err error) {
	cfg := s.cfg.ModelScan
	if !cfg.Enabled {
		return false, 0, nil
	}

	// Primary target, plus one additional Scan+write per group (e.g. a
	// --embedding CmdTemplate for embedding GGUFs) — each group is
	// independent, so one group's error does not prevent the others (or the
	// primary target) from being written.
	//
	// A group's own Match pattern is what it uses to claim files as its
	// own; those same patterns are collected here and excluded from the
	// primary scan, so a group sharing Dirs with the primary target (e.g.
	// an embedding GGUF sitting in the same HF-cache folder as chat models)
	// doesn't also get picked up by the primary scan and launched with the
	// wrong CmdTemplate.
	groupMatches := make([]string, 0, len(cfg.Groups))
	for _, g := range cfg.Groups {
		if strings.TrimSpace(g.Match) != "" {
			groupMatches = append(groupMatches, g.Match)
		}
	}

	targets := make([]modelscan.Options, 0, 1+len(cfg.Groups))
	targets = append(targets, modelscan.Options{
		Dirs:            cfg.Dirs,
		Extensions:      cfg.Extensions,
		CmdTemplate:     cfg.CmdTemplate,
		NamePrefix:      cfg.NamePrefix,
		OutputPath:      cfg.OutputFile,
		ExcludePatterns: groupMatches,
		Env:             cfg.Env,
		TTL:             cfg.TTL,
	})
	for _, g := range cfg.Groups {
		targets = append(targets, modelscan.Options{
			Dirs:        g.Dirs,
			Extensions:  g.Extensions,
			CmdTemplate: g.CmdTemplate,
			NamePrefix:  g.NamePrefix,
			OutputPath:  g.OutputFile,
			NamePattern: g.Match,
			Env:         g.Env,
			TTL:         g.TTL,
		})
	}

	var firstErr error
	type scanned struct {
		opts  modelscan.Options
		data  []byte
		names []string
	}
	var results []scanned
	var local []string
	for _, opts := range targets {
		data, names, scanErr := modelscan.Scan(opts)
		if scanErr != nil {
			if firstErr == nil {
				firstErr = scanErr
			}
			continue
		}
		results = append(results, scanned{opts, data, names})
		local = append(local, names...)
	}

	// The GPU nodes' files first: a file that is now here too has to leave
	// that fragment before it appears in this one, or the config would
	// define the model twice.
	if firstErr == nil {
		w, err := s.writeNodeModels(targets[0], local)
		if err != nil {
			firstErr = err
		}
		wrote = wrote || w
	}

	for _, r := range results {
		w, writeErr := modelscan.WriteIfChanged(r.opts.OutputPath, r.data)
		if writeErr != nil {
			if firstErr == nil {
				firstErr = writeErr
			}
			continue
		}
		wrote = wrote || w
		count += len(r.names)
	}

	return wrote, count, firstErr
}

// handleAPIRescanModels is the explicit, synchronous trigger: POST
// /api/models/rescan. It scans immediately and reports what it found, so a
// caller (e.g. a button in another app) gets a direct answer rather than
// having to poll /v1/models and guess whether a scan happened.
func (s *Server) handleAPIRescanModels(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if !s.cfg.ModelScan.Enabled {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": "modelScan is not enabled in config",
		})
		return
	}

	wrote, count, err := s.runModelScan()
	if err != nil {
		s.proxylog.Warnf("modelscan: rescan failed: %v", err)
		w.WriteHeader(http.StatusInternalServerError)
		json.NewEncoder(w).Encode(map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}

	s.proxylog.Infof("modelscan: rescan found %d models, config changed=%v", count, wrote)
	json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"models":  count,
		"changed": wrote,
	})
}

// triggerBackgroundModelScan runs a scan in the background, logging any
// error rather than surfacing one to the caller. Used by handleListModels
// so that GET /v1/models — the endpoint every OpenAI-compatible client
// (including a "Refresh models" button) already calls — also keeps the
// generated models fragment current, without making that request slower or
// fail because of a scan problem. Because runModelScan only writes when
// content actually changed, calling this on every /v1/models hit does not
// cause needless reloads (and therefore does not restart already-loaded
// models) when the directory hasn't changed since the last scan.
func (s *Server) triggerBackgroundModelScan() {
	if !s.cfg.ModelScan.Enabled {
		return
	}
	go func() {
		wrote, count, err := s.runModelScan()
		if err != nil {
			s.proxylog.Warnf("modelscan: background scan failed: %v", err)
			return
		}
		if wrote {
			s.proxylog.Infof("modelscan: background scan found %d models, config changed", count)
		}
	}()
}
