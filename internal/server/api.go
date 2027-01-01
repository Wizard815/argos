package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/event"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/Wizard815/Argos/internal/swaputil"
)

// modelRecord is one entry in the OpenAI-compatible /v1/models listing.
type modelRecord struct {
	ID                  string         `json:"id"`
	Object              string         `json:"object"`
	Created             int64          `json:"created"`
	OwnedBy             string         `json:"owned_by"`
	Name                string         `json:"name,omitempty"`
	Description         string         `json:"description,omitempty"`
	Architecture        map[string]any `json:"architecture,omitempty"`
	Capabilities        map[string]any `json:"capabilities,omitempty"`
	SupportedParameters []string       `json:"supported_parameters,omitempty"`
	ContextLength       int            `json:"context_length,omitempty"`
	ContextWindow       int            `json:"context_window,omitempty"`
	Meta                map[string]any `json:"meta,omitempty"`
	Status              map[string]any `json:"status"`
}

// cappedMetadataKeys are top-level /v1/models fields produced by the
// capabilities renderer. If a model's metadata block defines any of these
// keys, the renderer's values win and the metadata keys are dropped.
var cappedMetadataKeys = map[string]struct{}{
	"architecture":         {},
	"capabilities":         {},
	"supported_parameters": {},
	"context_length":       {},
	"context_window":       {},
}

// renderCapabilities converts a model's capabilities config into additional
// /v1/models fields. Returns zero values when caps.Empty() is true.
func renderCapabilities(caps config.ModelCapConfig) (arch map[string]any, capsMap map[string]any, params []string, ctxLen int) {
	if caps.Empty() {
		return
	}

	hasIn := len(caps.In) > 0
	hasOut := len(caps.Out) > 0

	if hasIn || hasOut {
		arch = make(map[string]any)
	}
	if hasIn {
		arch["input_modalities"] = caps.In
	}
	if hasOut {
		arch["output_modalities"] = caps.Out
	}
	if hasIn && hasOut {
		arch["modality"] = strings.Join(caps.In, "+") + "->" + strings.Join(caps.Out, "+")
	}

	// Build capabilities map only if there's something to put in it.
	if hasIn || hasOut || caps.Tools || caps.Reranker {
		capsMap = make(map[string]any)
	}

	if hasIn {
		if contains(caps.In, "image") {
			capsMap["vision"] = true
		}
	}
	if hasIn && hasOut {
		if contains(caps.In, "audio") && contains(caps.Out, "text") {
			capsMap["audio_transcriptions"] = true
		}
		if contains(caps.In, "text") && contains(caps.Out, "audio") {
			capsMap["audio_speech"] = true
		}
		if contains(caps.In, "text") && contains(caps.Out, "image") {
			capsMap["image_generation"] = true
		}
		if contains(caps.In, "image") && contains(caps.Out, "image") {
			capsMap["image_to_image"] = true
		}
	}

	if caps.Tools {
		capsMap["function_calling"] = true
		params = []string{"tools", "tool_choice"}
	}

	if caps.Reranker {
		capsMap["reranker"] = true
	}

	if caps.Context > 0 {
		ctxLen = caps.Context
	}

	return
}

// contains reports whether s is present in ss.
func contains(ss []string, s string) bool {
	for _, v := range ss {
		if v == s {
			return true
		}
	}
	return false
}

// filterCappedMetadata returns metadata with renderer-owned keys removed.
func filterCappedMetadata(md map[string]any) map[string]any {
	if len(md) == 0 {
		return nil
	}
	filtered := make(map[string]any, len(md))
	for k, v := range md {
		if _, capped := cappedMetadataKeys[k]; !capped {
			filtered[k] = v
		}
	}
	if len(filtered) == 0 {
		return nil
	}
	return filtered
}

// handleListModels serves the OpenAI-compatible model listing: the models
// (with optional aliases) and selectors.
func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	// Every OpenAI-compatible client's "refresh models" action calls this
	// endpoint, so it doubles as the trigger for keeping the generated
	// modelscan fragment current. Fire-and-forget: it must not add latency
	// to, or fail, an ordinary model listing request. See modelscan_api.go.
	s.triggerBackgroundModelScan()
	// Same idea for the Odysseus integration: keep the generated profiles
	// current off the endpoint clients already poll, without adding latency
	// here. Coalesced internally so a burst of listings causes at most one call.
	s.triggerBackgroundOdysseusRefresh()

	created := time.Now().Unix()
	data := make([]modelRecord, 0, len(s.cfg.Models)+len(s.cfg.Selectors))
	running := s.listedRunning()
	modelIDs := make(map[string]struct{})

	modelStatus := func(id string) string {
		if _, ok := running[id]; ok {
			return "loaded"
		}
		return "unloaded"
	}

	newRecord := func(
		id, name, description string,
		metadata map[string]any,
		caps config.ModelCapConfig,
		status string,
		internalMetadata map[string]any,
		contextFromCmd int,
	) modelRecord {
		rec := modelRecord{
			ID:          id,
			Object:      "model",
			Created:     created,
			OwnedBy:     "argos",
			Name:        strings.TrimSpace(name),
			Description: strings.TrimSpace(description),
			Status:      map[string]any{"value": status},
		}
		rec.Architecture, rec.Capabilities, rec.SupportedParameters, rec.ContextLength = renderCapabilities(caps)
		// A scanned model declares no capabilities, so the window its command
		// allocates is the only number Argos has before the child runs.
		// Without it a client cannot size its prompts against the real window
		// and substitutes a guess of its own.
		if rec.ContextLength == 0 {
			rec.ContextLength = contextFromCmd
		}
		// context_window mirrors context_length for OpenAI-compatible gateways
		// (e.g. Bifrost) that read the context size from this field name.
		rec.ContextWindow = rec.ContextLength
		if !caps.Empty() {
			metadata = filterCappedMetadata(metadata)
		}
		argosMetadata := make(map[string]any, len(metadata)+len(internalMetadata))
		for key, value := range metadata {
			argosMetadata[key] = value
		}
		for key, value := range internalMetadata {
			argosMetadata[key] = value
		}
		if len(argosMetadata) > 0 || rec.ContextLength > 0 {
			rec.Meta = make(map[string]any)
			if len(argosMetadata) > 0 {
				rec.Meta["argos"] = argosMetadata
			}
			if rec.ContextLength > 0 {
				rec.Meta["n_ctx"] = rec.ContextLength
			}
		}
		return rec
	}

	// an outside client sees the profiles by their labels and no bare base
	// models (publiclist.go); ?all=1 is the whole list, for the engine's pages
	outside := fromOutside(r) && r.URL.Query().Get("all") == ""
	short := map[string]string{}
	names := s.publicSettings().Names
	if outside {
		short = s.shortNames()
	}
	// which PC each model is set to run on, for the builder's folders
	var pcs router.PCReporter
	var spread map[string][]string
	if nodes.Default.Token() != "" {
		pcs, _ = s.local.(router.PCReporter)
		spread = nodes.Default.Spread()
	}
	for id, mc := range s.cfg.Models {
		modelIDs[id] = struct{}{}
		for _, alias := range mc.Aliases {
			modelIDs[alias] = struct{}{}
		}

		if mc.Unlisted || (outside && s.unlistedForOutside(id, mc)) {
			continue
		}
		status := modelStatus(id)
		internalMetadata := map[string]any{"type": "model"}
		if len(mc.Aliases) > 0 {
			internalMetadata["aliases"] = mc.Aliases
		}
		// Expose the launch configuration so the UI can show exactly what will
		// be run for this model, and so a client can confirm that an active
		// profile rewrote the ID to the right variant. cmd still carries
		// Argos's own ${PORT} macro, which is how it is written in config.
		if strings.TrimSpace(mc.Cmd) != "" {
			internalMetadata["cmd"] = mc.Cmd
		}
		if len(mc.Env) > 0 {
			internalMetadata["env"] = mc.Env
		}
		// the profile a request for this model runs: its name says so, so a
		// client's model picker shows which default it gets
		name := mc.Name
		if target, pinned := s.requestPin(id); pinned && strings.HasPrefix(target, id+"--") {
			internalMetadata["default_profile"] = target
			if name == "" {
				name = id
			}
			name = fmt.Sprintf("%s (default: %s)", name, strings.TrimPrefix(target, id+"--"))
		}
		// a profile <base>--<label>: say which model and which profile it is,
		// so a client can group profiles under their model and show the
		// profile's own name; an outside client gets that name alone
		if base, label, ok := strings.Cut(id, "--"); ok && label != "" && !isGeneratedCopy(id) {
			if _, known := s.cfg.Models[base]; known {
				internalMetadata["base_model"] = base
				internalMetadata["profile"] = label
				if outside {
					name = label
				}
			}
		}
		if pcs != nil {
			internalMetadata["runs_on"] = pcs.RunsOn(id)
			if _, every := spread[id]; every {
				internalMetadata["runs_on"] = router.AnyPC
			}
		}
		listedAs := id
		if outside {
			if listedAs = publicName(id, short, names); listedAs != id {
				internalMetadata["model_id"] = id
			}
		}
		data = append(data, newRecord(listedAs, name, mc.Description, mc.Metadata, mc.Capabilities, status, internalMetadata, config.ContextSizeFromCommand(s.effectiveCommand(id, mc.Cmd))))

		if s.cfg.IncludeAliasesInList {
			for _, alias := range mc.Aliases {
				if alias := strings.TrimSpace(alias); alias != "" {
					data = append(data, newRecord(
						alias,
						mc.Name,
						mc.Description,
						mc.Metadata,
						mc.Capabilities,
						status,
						map[string]any{"type": "alias", "modelID": id},
						config.ContextSizeFromCommand(s.effectiveCommand(id, mc.Cmd)),
					))
				}
			}
		}
	}

	for selectorID, selector := range s.cfg.Selectors {
		modelIDs[selectorID] = struct{}{}
		if selector.Unlisted {
			continue
		}
		status := "unloaded"
		for _, target := range selector.Targets {
			modelID, local := s.cfg.RealModelName(target)
			if local {
				state := running[modelID]
				if state == process.StateReady || state == process.StateStarting {
					status = "loaded"
				}
			}
			if selector.Strategy == config.SelectorStrategyPin || status == "loaded" {
				break
			}
		}
		internalMetadata := map[string]any{
			"type":     "selector",
			"strategy": selector.Strategy,
			"targets":  selector.Targets,
		}
		if selector.Strategy == config.SelectorStrategySpillover {
			internalMetadata["spillover"] = selector.Settings.Spillover
		}
		data = append(data, newRecord(
			selectorID,
			selector.Name,
			selector.Description,
			selector.Metadata,
			config.ModelCapConfig{},
			status,
			internalMetadata,
			0,
		))
	}

	if profile, ok := s.cfg.Profiles[s.ActiveProfile()]; ok {
		for pin, target := range profile.Pins {
			if target == "" {
				continue
			}
			if _, shadowsModel := modelIDs[pin]; shadowsModel {
				continue
			}
			data = append(data, newRecord(
				pin,
				"",
				"",
				nil,
				config.ModelCapConfig{},
				"unloaded",
				map[string]any{"type": "profile"},
				0,
			))
		}
	}

	sort.Slice(data, func(i, j int) bool { return data[i].ID < data[j].ID })
	if isTailcatRequest(r.Context()) {
		exposed := s.cfg.Tailcat
		filtered := data[:0]
		if exposed != nil {
			for _, record := range data {
				if tailcatModelAllowed(exposed.Models, record.ID) {
					filtered = append(filtered, record)
				}
			}
		}
		data = filtered
	}

	// Echo the Origin so browser clients can read the listing.
	if origin := r.Header.Get("Origin"); origin != "" {
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"object": "list",
		"data":   data,
	})
}

// runningModel is one entry in the /running listing.
type runningModel struct {
	Model       string `json:"model"`
	State       string `json:"state"`
	Cmd         string `json:"cmd"`
	Proxy       string `json:"proxy"`
	TTL         int    `json:"ttl"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// handleUnload stops every running model process.
func (s *Server) handleUnload(w http.ResponseWriter, r *http.Request) {
	s.local.Unload(0)
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

// handleRunning lists local processes that are not stopped, joining each model
// ID against its config for the cmd/proxy/ttl/name/description metadata.
func (s *Server) handleRunning(w http.ResponseWriter, r *http.Request) {
	states := s.listedRunning()
	list := make([]runningModel, 0, len(states))
	for id, state := range states {
		mc := s.cfg.Models[id]
		list = append(list, runningModel{
			Model:       id,
			State:       string(state),
			Cmd:         mc.Cmd,
			Proxy:       mc.Proxy,
			TTL:         mc.UnloadAfter,
			Name:        mc.Name,
			Description: mc.Description,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Model < list[j].Model })

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"running": list})
}

// discardResponseWriter satisfies http.ResponseWriter for preload requests,
// dropping the body while capturing the status code.
type discardResponseWriter struct {
	header http.Header
	status int
}

func (d *discardResponseWriter) Header() http.Header {
	if d.header == nil {
		d.header = make(http.Header)
	}
	return d.header
}

func (d *discardResponseWriter) Write(p []byte) (int, error) { return len(p), nil }

func (d *discardResponseWriter) WriteHeader(status int) { d.status = status }

// startPreload fires a background GET / at every model named in
// Hooks.OnStartup.Preload so they are warm before the first real request.
// Preload names are already resolved to real model IDs by config loading.
//
// The GET / only triggers the swap. Success is judged by whether the model's
// process reached StateReady, not by the upstream's response: many upstreams
// (llama-server built without its web UI, kokoro-fastapi, ...) answer "/"
// with 404 even though they are up and serving.
func (s *Server) startPreload() {
	models := s.cfg.Hooks.OnStartup.Preload
	if len(models) == 0 {
		return
	}
	go func() {
		for _, modelID := range models {
			// what a first request for it would start: its pinned or picked
			// profile, its LoRA host, or its copy on the first card or PC in reach
			target := s.effectiveModelID(modelID)
			if sel, ok := s.cfg.Selectors[modelID]; ok {
				for i, t := range sel.Targets {
					if id := s.modelID(t); i == 0 || (s.offlineWhy(target) != "" && s.offlineWhy(id) == "") {
						target = id
					}
				}
			}
			if !s.local.Handles(target) {
				s.proxylog.Warnf("preload: model %s is not a local model, skipping", modelID)
				continue
			}
			s.proxylog.Infof("preloading model: %s", modelID)

			req, err := http.NewRequestWithContext(s.shutdownCtx, http.MethodGet, "/", nil)
			if err != nil {
				continue
			}
			req = req.WithContext(swaputil.SetContext(req.Context(), swaputil.ReqContextData{Model: target, ModelID: target, Metadata: make(map[string]string)}))

			dw := &discardResponseWriter{status: http.StatusOK}
			s.local.ServeHTTP(dw, req)

			success := s.local.RunningModels()[target] == process.StateReady
			if !success {
				s.proxylog.Errorf("failed to preload model %s: not ready (status %d)", modelID, dw.status)
			}
			event.Emit(swaputil.ModelPreloadedEvent{ModelName: modelID, Success: success})
		}
	}()
}

// handleMetrics serves Prometheus-format performance metrics. Returns 503 when
// performance monitoring is disabled.
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if s.perf == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("# performance monitor not available\n"))
		return
	}
	s.perf.MetricsHandler().ServeHTTP(w, r)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func handleRootRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/ui", http.StatusFound)
}

func handleUpstreamRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/ui/models", http.StatusFound)
}

func handleComfyUIRedirect(w http.ResponseWriter, r *http.Request) {
	location := "/comfyui/"
	if r.URL.RawQuery != "" {
		location += "?" + r.URL.RawQuery
	}
	status := http.StatusPermanentRedirect
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		status = http.StatusMovedPermanently
	}
	http.Redirect(w, r, location, status)
}

// handleComfyUI proxies requests under /comfyui/ to the fixed local
// ComfyUI model. Its compatibility settings are applied while loading config.
func (s *Server) handleComfyUI(w http.ResponseWriter, r *http.Request) {
	if s.handedAway(config.ComfyUIModelID) && !s.local.Handles(config.ComfyUIModelID) {
		swaputil.SendError(w, r, fmt.Errorf("%s is shutting down", config.ComfyUIModelID)) // sent again to the next server
		return
	}
	if _, ok := s.cfg.Models[config.ComfyUIModelID]; !ok || !s.local.Handles(config.ComfyUIModelID) {
		swaputil.SendResponse(w, r, http.StatusNotFound, "local model "+config.ComfyUIModelID+" not found")
		return
	}

	// Strip the /comfyui prefix before forwarding. URL.Path and PathValue are
	// decoded, so retain the matching escaped suffix in RawPath exactly as the
	// generic /upstream handler does.
	remainingPath := "/" + strings.TrimPrefix(r.PathValue("comfyPath"), "/")
	escapedRemaining := swaputil.EscapedPathSuffix(r.URL.EscapedPath(), "/comfyui")
	r.URL.Path = remainingPath
	r.URL.RawPath = escapedRemaining

	// Only an explicit request for the ComfyUI root may start the model. Once
	// it is unloaded, stale browser requests for assets, APIs, or websockets
	// must not cause it to be loaded again.
	if remainingPath != "/" {
		state, ok := s.local.RunningModels()[config.ComfyUIModelID]
		if !ok || state != process.StateReady {
			swaputil.SendResponse(w, r, http.StatusConflict,
				"model "+config.ComfyUIModelID+" is not loaded; only /comfyui/ can start it")
			return
		}
	}

	*r = *r.WithContext(swaputil.SetContext(r.Context(), swaputil.ReqContextData{
		ApiKey:   swaputil.ExtractAPIKey(r),
		Model:    config.ComfyUIModelID,
		ModelID:  config.ComfyUIModelID,
		Metadata: make(map[string]string),
	}))
	s.local.ServeHTTP(w, r)
}

// handleUpstream proxies ANY request under /upstream/<model>/<path> directly to
// the model's process, bypassing model dispatch by body/query inspection.
func (s *Server) handleUpstream(w http.ResponseWriter, r *http.Request) {
	upstreamPath := r.PathValue("upstreamPath")

	searchName, modelID, remainingPath, found := swaputil.FindModelInPath(s.cfg, "/"+upstreamPath)
	if !found {
		swaputil.SendResponse(w, r, http.StatusNotFound, "model not found")
		return
	}

	// Redirect /upstream/model to /upstream/model/ so relative URLs in upstream
	// responses resolve. 301 for GET/HEAD, 308 otherwise to preserve the method.
	if remainingPath == "/" && !strings.HasSuffix(r.URL.Path, "/") {
		newPath := "/upstream/" + searchName + "/"
		if r.URL.RawQuery != "" {
			newPath += "?" + r.URL.RawQuery
		}
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			http.Redirect(w, r, newPath, http.StatusMovedPermanently)
		} else {
			http.Redirect(w, r, newPath, http.StatusPermanentRedirect)
		}
		return
	}

	// Strip the /upstream/<model> prefix before forwarding. URL.Path is decoded,
	// so retain the matching escaped suffix in RawPath for the reverse proxy.
	escapedRemaining := swaputil.EscapedPathSuffix(r.URL.EscapedPath(), "/upstream/"+searchName)
	r.URL.Path = remainingPath
	r.URL.RawPath = escapedRemaining
	// Pin the resolved model so the router skips body/query extraction.
	*r = *r.WithContext(swaputil.SetContext(r.Context(), swaputil.ReqContextData{Model: searchName, ModelID: modelID, Metadata: make(map[string]string)}))

	// If the path matches an upstream.ignorePaths entry and the model is
	// not already loaded, refuse the request without triggering a swap. The
	// server was not able to process the response because the model was not
	// already loaded.
	for _, re := range s.cfg.Upstream.IgnorePaths {
		if !re.MatchString(remainingPath) {
			continue
		}
		if s.local.Handles(modelID) {
			state, ok := s.local.RunningModels()[modelID]
			if !ok || state != process.StateReady {
				swaputil.SendResponse(w, r, http.StatusConflict,
					fmt.Sprintf("model %s is not loaded; path matches upstream.ignorePaths", modelID))
				return
			}
		}
		// The model is already loaded, so no swap would be triggered. Fall
		// through to normal dispatch.
		break
	}

	if !s.local.Handles(modelID) && s.handedAway(modelID) {
		swaputil.SendError(w, r, fmt.Errorf("%s is shutting down", modelID)) // sent again to the next server (modelHandler)
		return
	}
	if !s.local.Handles(modelID) {
		swaputil.SendResponse(w, r, http.StatusNotFound, "no router for model "+modelID)
		return
	}
	if why := s.offlineWhy(modelID); why != "" {
		swaputil.SendResponse(w, r, http.StatusServiceUnavailable, why)
		return
	}
	s.local.ServeHTTP(w, r)
}
