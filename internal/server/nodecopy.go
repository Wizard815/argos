package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
)

// launchArgs is the process.LaunchArgsPolicy: a model's per-PC settings for
// the machine it is about to run on. A model split across PCs keeps its own.
func (s *Server) launchArgs(modelID string, argv, env []string) []string {
	if envValue(env, process.SplitEnv) != "" {
		return argv
	}
	machine := envValue(env, process.NodeEnv)
	if machine == "" {
		machine = nodes.Local
	}
	flags := nodes.Default.PC(modelID, machine).Flags
	if flags == "" {
		return argv
	}
	words, err := config.SanitizeCommand("x " + flags)
	if err != nil {
		s.proxylog.Warnf("nodes: %s: ignoring its settings for %s: %v", modelID, machine, err)
		return argv
	}
	s.proxylog.Infof("nodes: %s starts on %s with %s", modelID, machine, flags)
	return nodes.ApplyFlags(argv, words[1:])
}

// copyModelFiles is the process.LaunchPrepare: with copying on, the files the
// node lacks are sent there before llama-server starts.
func (s *Server) copyModelFiles(ctx context.Context, modelID string, argv, env []string, out io.Writer) error {
	node := envValue(env, process.NodeEnv)
	if node == "" || !nodes.Default.CopyOn() {
		return nil
	}
	items, _ := nodes.Default.CopyPlan(node, argv)
	if len(items) == 0 {
		return nil
	}
	return nodes.Default.Copy(ctx, node, items, func(line string) {
		fmt.Fprintf(out, "argos: %s\n", line)
		if !strings.Contains(line, "%") {
			s.proxylog.Infof("nodes: %s: %s", modelID, line)
		}
	})
}

// handleAPINodeCopy switches copying model files to nodes on or off.
func (s *Server) handleAPINodeCopy(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<12)).Decode(&body); err != nil || body.Enabled == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": `send {"enabled": true} or {"enabled": false}`})
		return
	}
	if err := nodes.Default.SetCopy(*body.Enabled); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	s.proxylog.Infof("nodes: copying missing model files is %s", map[bool]string{true: "on", false: "off"}[*body.Enabled])
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "enabled": *body.Enabled,
		"saved": s.cfg.Routing.Router.Settings.Pool.Nodes.PrefsFile != ""})
}

// handleAPINodeSettings sets what differs in a model's launch on one machine.
func (s *Server) handleAPINodeSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Model   string  `json:"model"`
		Machine string  `json:"machine"`
		Flags   string  `json:"flags"`
		VRAMGiB float64 `json:"vram_gib"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	model := body.Model
	if real, ok := s.cfg.RealModelName(model); ok {
		model = real
	}
	if _, ok := s.cfg.Models[model]; !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "no model " + model})
		return
	}
	// read the flags as the launch will, so quotes are checked the same way
	if strings.TrimSpace(body.Flags) != "" {
		words, err := config.SanitizeCommand("x " + body.Flags)
		if err == nil {
			err = nodes.CheckOverride(words[1:])
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	if err := nodes.Default.SetPC(model, body.Machine, nodes.PCSettings{Flags: body.Flags, VRAMGiB: body.VRAMGiB}); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "model": model, "pc_settings": nodes.Default.PCAll(model),
		"note": "applies the next time the model loads"})
}
