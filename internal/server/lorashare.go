package server

import (
	"bytes"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wizard815/Argos/internal/chain"
	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/swaputil"
	"github.com/tidwall/sjson"
)

// LoRA profiles. Profiles of one model that differ only in their LoRAs share
// one llama-server: the host loads every LoRA they use, switched off, and each
// request carries the strengths of the profile it asked for. So picking another
// LoRA profile in an app switches LoRAs per request instead of unloading the
// model and loading another copy.
//
// The profile decides the LoRAs, never the app: a "lora" field an app sends is
// replaced on every request to a LoRA profile or its host.
//
// This runs after the profile pins and selectors (so a pinned or selected
// LoRA profile is handled too) and before the request context, so everything
// after it (scheduling, slots, metrics) sees the host model that serves it.

// HeaderLoraProfile names the LoRA profile a request asked for once it has
// been sent to its host, for the logs.
const HeaderLoraProfile = "X-Argos-Lora-Profile"

// CreateLoraShareMiddleware sets the LoRA strengths of a LoRA profile's
// requests and sends them to the host model's process.
func CreateLoraShareMiddleware(s *Server) chain.Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/upstream/") {
				// /upstream/<profile>/... (Argos's "load this profile"): its host's process
				path := r.PathValue("upstreamPath")
				for id, mc := range s.cfg.Models {
					if mc.Lora.Host != "" && (path == id || strings.HasPrefix(path, id+"/")) {
						if updated, err := swaputil.ReplaceRequestModel(r, id, mc.Lora.Host); err == nil {
							r = updated
						}
						break
					}
				}
				next.ServeHTTP(w, r)
				return
			}
			model, err := swaputil.ExtractModel(r)
			if err != nil || model == "" {
				next.ServeHTTP(w, r)
				return
			}
			id, found := s.cfg.RealModelName(model)
			if !found {
				next.ServeHTTP(w, r)
				return
			}
			share := s.cfg.Models[id].Lora
			if !share.Active() {
				next.ServeHTTP(w, r)
				return
			}
			if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
				if err := setRequestLora(r, share); err != nil {
					swaputil.SendResponse(w, r, http.StatusBadRequest, err.Error())
					return
				}
			}
			if share.Host != "" {
				updated, err := swaputil.ReplaceRequestModel(r, model, share.Host)
				if err != nil {
					swaputil.SendResponse(w, r, http.StatusBadRequest, err.Error())
					return
				}
				r = updated
				r.Header.Set(HeaderLoraProfile, id)
			}
			next.ServeHTTP(w, r)
		})
	}
}

// setRequestLora replaces the body's "lora" with the profile's strengths.
func setRequestLora(r *http.Request, share config.LoraShare) error {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(body)) == 0 {
		r.Body = io.NopCloser(bytes.NewReader(body))
		return nil
	}
	if body, err = sjson.SetBytes(body, "lora", share.RequestLora()); err != nil {
		return err
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	r.Header.Del("Transfer-Encoding")
	r.Header.Set("Content-Length", strconv.Itoa(len(body)))
	r.ContentLength = int64(len(body))
	return nil
}

// loraHostOf is the model whose process serves id: its LoRA host, or id.
func (s *Server) loraHostOf(id string) string {
	if mc, ok := s.cfg.Models[id]; ok && mc.Lora.Host != "" {
		return mc.Lora.Host
	}
	return id
}
