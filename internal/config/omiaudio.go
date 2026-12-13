package config

import (
	"fmt"
	"strings"
)

// OmiAudioConfig turns on Argos's Omi audio service: a second listener that
// speaks the wire protocol the Omi backend uses for its self-hosted audio
// (live WebSocket transcription, file transcription, speaker embeddings, TTS).
// Every model call it makes goes back through Argos's own API, so the work is
// scheduled, logged and counted like any other app's.
type OmiAudioConfig struct {
	// Listen is the address of the Omi audio listener, e.g. ":8082". Empty
	// turns the service off. Changing it requires restarting Argos.
	Listen string `yaml:"listen"`
	// URL is where model calls go: Argos's public port, by default.
	URL string `yaml:"url"`
	// APIKey is sent as the Bearer key on model calls. Use ${env.NAME}.
	APIKey string `yaml:"apiKey"`
	// App is sent as X-Argos-App on model calls.
	App string `yaml:"app"`
	// STTModel transcribes speech (POST /v1/audio/transcriptions).
	STTModel string `yaml:"sttModel"`
	// TTSModel and TTSVoice speak (POST /v1/audio/speech).
	TTSModel string `yaml:"ttsModel"`
	TTSVoice string `yaml:"ttsVoice"`
	// EmbedModel returns speaker embeddings at /upstream/<model>/embed. Empty
	// labels every segment SPEAKER_00 and answers /v2/embedding with 503.
	EmbedModel string `yaml:"embedModel"`
	// Language is sent with every transcription; "auto" lets the model detect it.
	Language string `yaml:"language"`
	// SpeakerMatch is the cosine similarity at which a voice counts as a
	// speaker already heard in the same stream or file.
	SpeakerMatch float64 `yaml:"speakerMatch"`
	// MinSilenceMs of quiet ends an utterance; MaxUtteranceSeconds cuts
	// continuous speech at its quietest recent moment.
	MinSilenceMs        int     `yaml:"minSilenceMs"`
	MaxUtteranceSeconds float64 `yaml:"maxUtteranceSeconds"`
}

// OmiAudioDefaults returns c with every unset field at its default.
func (c OmiAudioConfig) OmiAudioDefaults() OmiAudioConfig {
	if c.URL == "" {
		c.URL = "http://127.0.0.1:8080"
	}
	c.URL = strings.TrimRight(c.URL, "/")
	if c.App == "" {
		c.App = "omi"
	}
	if c.STTModel == "" {
		c.STTModel = "whisper-1"
	}
	if c.TTSModel == "" {
		c.TTSModel = "tts-1"
	}
	if c.TTSVoice == "" {
		c.TTSVoice = "af_heart"
	}
	if c.Language == "" {
		c.Language = "en"
	}
	if c.SpeakerMatch == 0 {
		c.SpeakerMatch = 0.75
	}
	if c.MinSilenceMs == 0 {
		c.MinSilenceMs = 1000
	}
	if c.MaxUtteranceSeconds == 0 {
		c.MaxUtteranceSeconds = 12
	}
	return c
}

func validateOmiAudioConfig(cfg *Config) error {
	c := cfg.OmiAudio
	if c == nil {
		return nil
	}
	if c.SpeakerMatch < 0 || c.SpeakerMatch > 1 {
		return fmt.Errorf("omiAudio.speakerMatch: must be between 0 and 1, got %v", c.SpeakerMatch)
	}
	if c.MinSilenceMs < 0 {
		return fmt.Errorf("omiAudio.minSilenceMs: must not be negative")
	}
	if c.MaxUtteranceSeconds < 0 {
		return fmt.Errorf("omiAudio.maxUtteranceSeconds: must not be negative")
	}
	if c.URL != "" && !strings.HasPrefix(c.URL, "http://") && !strings.HasPrefix(c.URL, "https://") {
		return fmt.Errorf("omiAudio.url: must start with http:// or https://")
	}
	return nil
}
