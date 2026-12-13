package main

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/omiaudio"
)

// omiAudioRuntime is the Omi audio listener (config omiAudio), when on.
type omiAudioRuntime struct {
	listen string
	svc    *omiaudio.Service
	srv    *http.Server
}

// startOmiAudio starts the listener when cfg.OmiAudio.listen is set; nil otherwise.
func startOmiAudio(cfg config.Config, log *logmon.Monitor) (*omiAudioRuntime, error) {
	if cfg.OmiAudio == nil || cfg.OmiAudio.Listen == "" {
		return nil, nil
	}
	ln, err := net.Listen("tcp", cfg.OmiAudio.Listen)
	if err != nil {
		return nil, err
	}
	svc := omiaudio.New(*cfg.OmiAudio, log)
	rt := &omiAudioRuntime{listen: cfg.OmiAudio.Listen, svc: svc, srv: &http.Server{Handler: svc}}
	go func() {
		if err := rt.srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Warnf("omi audio listener stopped: %v", err)
		}
	}()
	c := cfg.OmiAudio.OmiAudioDefaults()
	log.Infof("Omi audio listening on %s (stt %s, tts %s, speakers %q, via %s)", cfg.OmiAudio.Listen, c.STTModel, c.TTSModel, c.EmbedModel, c.URL)
	return rt, nil
}

// update applies a reloaded config. The listen address only changes on restart.
func (rt *omiAudioRuntime) update(cfg config.Config, log *logmon.Monitor) {
	if rt == nil {
		if cfg.OmiAudio != nil && cfg.OmiAudio.Listen != "" {
			log.Warnf("omiAudio.listen was set by a reload; restart Argos to start the Omi audio listener")
		}
		return
	}
	if cfg.OmiAudio == nil || cfg.OmiAudio.Listen != rt.listen {
		log.Warnf("omiAudio.listen changed or was removed; it takes effect when Argos restarts (still on %s)", rt.listen)
	}
	if cfg.OmiAudio != nil {
		rt.svc.Update(*cfg.OmiAudio)
	}
}

func (rt *omiAudioRuntime) shutdown(ctx context.Context) error {
	if rt == nil {
		return nil
	}
	return rt.srv.Shutdown(ctx)
}
