package config

import (
	"errors"
	"fmt"
	"runtime"
)

const (
	MODEL_CONFIG_DEFAULT_TTL   = -1
	MODEL_CONFIG_DEFAULT_PROXY = "http://localhost:${PORT}"
	comfyUIConcurrencyLimit    = 50

	// ComfyUIModelID identifies the model used by the /comfyui endpoint.
	ComfyUIModelID = "comfyui_auto"
)

var validModalities = map[string]struct{}{
	"text":  {},
	"audio": {},
	"image": {},
	"video": {},
}

// ModelCapConfig defines what modalities and features a model supports.
// Used in /v1/models to inform clients. An empty block (all zero values) is
// treated as not configured.
type ModelCapConfig struct {
	In       []string `yaml:"in"`
	Out      []string `yaml:"out"`
	Tools    bool     `yaml:"tools"`
	Reranker bool     `yaml:"reranker"`
	Context  int      `yaml:"context"`
}

// Empty returns true when all fields are at their zero values.
func (c ModelCapConfig) Empty() bool {
	return len(c.In) == 0 && len(c.Out) == 0 && !c.Tools && !c.Reranker && c.Context == 0
}

// Validate checks that all modality values are recognized and context is
// non-negative. Returns an error if any value is invalid.
func (c ModelCapConfig) Validate() error {
	for _, m := range c.In {
		if _, ok := validModalities[m]; !ok {
			return fmt.Errorf("capabilities.in: invalid modality %q, must be one of: text, audio, image, video", m)
		}
	}
	for _, m := range c.Out {
		if _, ok := validModalities[m]; !ok {
			return fmt.Errorf("capabilities.out: invalid modality %q, must be one of: text, audio, image, video", m)
		}
	}
	if c.Context < 0 {
		return errors.New("capabilities.context: must be >= 0")
	}
	return nil
}

// TimeoutsConfig holds timeout settings for proxy connections
// 0 = no timeout
type TimeoutsConfig struct {
	Connect        int `yaml:"connect"`
	KeepAlive      int `yaml:"keepalive"`
	ResponseHeader int `yaml:"responseHeader"`
	TLSHandshake   int `yaml:"tlsHandshake"`
	ExpectContinue int `yaml:"expectContinue"`
	IdleConn       int `yaml:"idleConn"`
}

// Validate rejects a negative connect or tlsHandshake timeout. Go reads a
// negative net.Dialer Timeout or http.Transport TLSHandshakeTimeout as a
// deadline that has already passed, so every dial or TLS handshake to the
// upstream would fail at once; 0 disables the timeout.
func (t TimeoutsConfig) Validate() error {
	if t.Connect < 0 {
		return errors.New("timeouts.connect must be >= 0 (0 disables it)")
	}
	if t.TLSHandshake < 0 {
		return errors.New("timeouts.tlsHandshake must be >= 0 (0 disables it)")
	}
	return nil
}

// CompatConfig holds compatibility settings for upstream applications.
type CompatConfig struct {
	// IgnoreWebsockets prevents websocket connections from participating in
	// model lifecycle activity such as swapping, concurrency, and TTL tracking.
	IgnoreWebsockets bool `yaml:"ignoreWebsockets"`
}

type ModelConfig struct {
	Cmd     string   `yaml:"cmd"`
	CmdStop string   `yaml:"cmdStop"`
	Proxy   string   `yaml:"proxy"`
	Aliases []string `yaml:"aliases"`
	Env     []string `yaml:"env"`
	// Cwd is the folder the model's process starts in. Empty: the engine's own.
	// Servers installed from source (Kokoro, ComfyUI) find their files relative
	// to their own folder, so they need it.
	Cwd           string `yaml:"cwd"`
	CheckEndpoint string `yaml:"checkEndpoint"`
	UnloadAfter   int    `yaml:"ttl"`
	UnloadTimeout int    `yaml:"unloadTimeout"`
	Unlisted      bool   `yaml:"unlisted"`
	UseModelName  string `yaml:"useModelName"`

	// #179 for /v1/models
	Name        string `yaml:"name"`
	Description string `yaml:"description"`

	// Limit concurrency of HTTP requests to process
	ConcurrencyLimit int `yaml:"concurrencyLimit"`

	// ConcurrencyQueue is how many requests over ConcurrencyLimit wait in line
	// for a free slot (0 = the default, 200; -1 = none: refused with a 429 at
	// once, as before).
	ConcurrencyQueue int `yaml:"concurrencyQueue"`

	// VRAM is the model's GPU memory footprint in GiB (weights + KV cache +
	// buffers). The pool router uses it to decide what fits. 0 estimates it
	// from the model file size.
	VRAM float64 `yaml:"vram"`

	// Model filters see issue #174
	Filters ModelFilters `yaml:"filters"`

	// Macros: see #264
	// Model level macros take precedence over the global macros
	Macros MacroList `yaml:"macros"`

	// Metadata: see #264
	// Arbitrary metadata that can be exposed through the API
	Metadata map[string]any `yaml:"metadata"`

	// override global setting
	SendLoadingState *bool `yaml:"sendLoadingState"`

	// DisableKeepAlives opens a new connection to the model for every
	// request. llama-server can close a pooled connection after a streamed
	// answer; the next POST reused it and failed with 502 "proxy error: EOF"
	// (llama-swap #1211). Overrides the global disableKeepAlives.
	DisableKeepAlives *bool `yaml:"disableKeepAlives"`

	// Timeout settings for proxy connections
	Timeouts TimeoutsConfig `yaml:"timeouts"`

	// Compatibility settings for upstream applications.
	Compat CompatConfig `yaml:"compat"`

	// Capabilities defines what modalities and features the model supports.
	Capabilities ModelCapConfig `yaml:"capabilities"`

	// Copy of HealthCheckTimeout from global config
	HealthCheckTimeout int `yaml:"healthCheckTimeout"`

	// Lora makes this model a LoRA profile: its requests carry its own LoRA
	// strengths, and, when Host is set, they run on the host model's process
	// instead of starting one of their own. Argos writes it for profiles of one
	// model that differ only in their LoRAs (internal/odysseus, shareLoras).
	Lora LoraShare `yaml:"lora"`
}

// LoraShare is one profile's LoRA strengths on a process that loaded every
// LoRA its profiles use, switched off (--lora-init-without-apply).
type LoraShare struct {
	// Host is the model whose process serves this profile; empty for the host.
	Host string `yaml:"host"`
	// Scales is the strength of each LoRA the host loaded, in its --lora order.
	Scales []float64 `yaml:"scales"`
}

// Active reports whether requests for this model get their LoRAs set by Argos.
func (l LoraShare) Active() bool {
	return l.Host != "" || len(l.Scales) > 0
}

// RequestLora is the per-request "lora" field llama-server reads.
func (l LoraShare) RequestLora() []map[string]any {
	out := make([]map[string]any, 0, len(l.Scales))
	for i, s := range l.Scales {
		out = append(out, map[string]any{"id": i, "scale": s})
	}
	return out
}

func (m *ModelConfig) UnmarshalYAML(unmarshal func(interface{}) error) error {
	type rawModelConfig ModelConfig
	defaults := rawModelConfig{
		Cmd:              "",
		CmdStop:          "",
		Proxy:            MODEL_CONFIG_DEFAULT_PROXY,
		Aliases:          []string{},
		Env:              []string{},
		CheckEndpoint:    "/health",
		UnloadAfter:      MODEL_CONFIG_DEFAULT_TTL, // use GlobalTTL
		UnloadTimeout:    0,                        // use global UnloadTimeout
		Unlisted:         false,
		UseModelName:     "",
		ConcurrencyLimit: 0,
		Name:             "",
		Description:      "",

		// matches http.DefaultTransport
		Timeouts: TimeoutsConfig{
			Connect:        30,
			KeepAlive:      30,
			ResponseHeader: 0,
			TLSHandshake:   10,
			ExpectContinue: 1,
			IdleConn:       90,
		},
	}

	// the default cmdStop to taskkill /f /t /pid ${PID}
	if runtime.GOOS == "windows" {
		defaults.CmdStop = "taskkill /f /t /pid ${PID}"
	}

	if err := unmarshal(&defaults); err != nil {
		return err
	}

	*m = ModelConfig(defaults)
	return nil
}

func (m *ModelConfig) SanitizedCommand() ([]string, error) {
	return SanitizeCommand(m.Cmd)
}

// ModelFilters embeds Filters and adds legacy support for strip_params field
// See issue #174
type ModelFilters struct {
	Filters `yaml:",inline"`
}

func (m *ModelFilters) UnmarshalYAML(unmarshal func(interface{}) error) error {
	type rawModelFilters ModelFilters
	defaults := rawModelFilters{}

	if err := unmarshal(&defaults); err != nil {
		return err
	}

	// Try to unmarshal with the old field name for backwards compatibility
	if defaults.StripParams == "" {
		var legacy struct {
			StripParams string `yaml:"strip_params"`
		}
		if legacyErr := unmarshal(&legacy); legacyErr != nil {
			return errors.New("failed to unmarshal legacy filters.strip_params: " + legacyErr.Error())
		}
		defaults.StripParams = legacy.StripParams
	}

	*m = ModelFilters(defaults)
	return nil
}

// SanitizedStripParams wraps Filters.SanitizedStripParams for backwards compatibility
// Returns ([]string, error) to match existing API
func (f ModelFilters) SanitizedStripParams() ([]string, error) {
	return f.Filters.SanitizedStripParams(), nil
}
