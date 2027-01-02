package config

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const DEFAULT_GROUP_ID = "(default)"
const DEFAULT_UNLOAD_TIMEOUT = 10
const (
	LogToStdoutProxy    = "proxy"
	LogToStdoutUpstream = "upstream"
	LogToStdoutBoth     = "both"
	LogToStdoutNone     = "none"
)

type MacroEntry struct {
	Name  string
	Value any
}

type MacroList []MacroEntry

// UnmarshalYAML implements custom YAML unmarshaling that preserves macro definition order
func (ml *MacroList) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("macros must be a mapping")
	}

	// yaml.Node.Content for a mapping contains alternating key/value nodes
	entries := make([]MacroEntry, 0, len(value.Content)/2)
	for i := 0; i < len(value.Content); i += 2 {
		keyNode := value.Content[i]
		valueNode := value.Content[i+1]

		var name string
		if err := keyNode.Decode(&name); err != nil {
			return fmt.Errorf("failed to decode macro name: %w", err)
		}

		var val any
		if err := valueNode.Decode(&val); err != nil {
			return fmt.Errorf("failed to decode macro value for '%s': %w", name, err)
		}

		entries = append(entries, MacroEntry{Name: name, Value: val})
	}

	*ml = entries
	return nil
}

// MarshalYAML renders the list back as an ordered mapping, the shape it is
// written in, rather than the default slice-of-structs. Only diagnostics such
// as the config__get_config tool marshal a Config, but when they do the macro
// block should read like the source file.
func (ml MacroList) MarshalYAML() (interface{}, error) {
	node := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, entry := range ml {
		var key, value yaml.Node
		if err := key.Encode(entry.Name); err != nil {
			return nil, fmt.Errorf("encoding macro name %q: %w", entry.Name, err)
		}
		if err := value.Encode(entry.Value); err != nil {
			return nil, fmt.Errorf("encoding macro value for %q: %w", entry.Name, err)
		}
		node.Content = append(node.Content, &key, &value)
	}
	return node, nil
}

// Get retrieves a macro value by name
func (ml MacroList) Get(name string) (any, bool) {
	for _, entry := range ml {
		if entry.Name == name {
			return entry.Value, true
		}
	}
	return nil, false
}

type GroupConfig struct {
	Swap       bool     `yaml:"swap"`
	Exclusive  bool     `yaml:"exclusive"`
	Persistent bool     `yaml:"persistent"`
	Members    []string `yaml:"members"`
}

// set default values for GroupConfig
func (c *GroupConfig) UnmarshalYAML(unmarshal func(interface{}) error) error {
	type rawGroupConfig GroupConfig
	defaults := rawGroupConfig{
		Swap:       true,
		Exclusive:  true,
		Persistent: false,
		Members:    []string{},
	}

	if err := unmarshal(&defaults); err != nil {
		return err
	}

	*c = GroupConfig(defaults)
	return nil
}

type HooksConfig struct {
	OnStartup HookOnStartup `yaml:"on_startup"`
}

type HookOnStartup struct {
	Preload []string `yaml:"preload"`
	Profile string   `yaml:"profile"`
}

type Store struct {
	Path     string        `yaml:"path"`
	Captures StoreCaptures `yaml:"captures"`
}

// StoreCaptures controls writing request/response captures to the store so
// they survive restarts and a collector can read them from the captures table
// or GET /api/captures.
type StoreCaptures struct {
	Enabled bool `yaml:"enabled"`
	// MaxRows is how many captures to keep, newest first. 0 means the default
	// (DefaultStoreCaptureMaxRows) and -1 keeps every capture.
	MaxRows int `yaml:"maxRows"`
	// SkipEmbeddings leaves embedding calls out of the captures table. Their
	// responses are long lists of numbers, often a megabyte a row, and are
	// no use to read back. Their activity rows are still kept.
	SkipEmbeddings bool `yaml:"skipEmbeddings"`
}

// DefaultStoreCaptureMaxRows is the capture retention used when
// store.captures.maxRows is left at 0.
const DefaultStoreCaptureMaxRows = 10000

// CaptureRetention returns the number of captures to keep, or 0 for no limit.
func (c StoreCaptures) CaptureRetention() int {
	switch {
	case c.MaxRows < 0:
		return 0
	case c.MaxRows == 0:
		return DefaultStoreCaptureMaxRows
	default:
		return c.MaxRows
	}
}

type UIConfig struct {
	Activity UIActivityConfig `yaml:"activity" json:"activity"`
}

type UIActivityConfig struct {
	SessionID []string `yaml:"session_id" json:"session_id"`
}

// ProfileConfig describes a runtime-selectable set of model ID rewrites.
// Empty pin targets disable the corresponding model ID while the profile is
// active. YAML null values decode to the same empty string representation.
type ProfileConfig struct {
	Description string            `yaml:"description" json:"description"`
	Pins        map[string]string `yaml:"pins" json:"pins"`
}

// UnmarshalYAML rejects the removed list-shaped profile syntax with a useful
// migration error while allowing null pin values to normalize to empty strings.
func (c *ProfileConfig) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("profile must be a mapping with description and pins; the legacy list syntax is no longer supported")
	}
	type rawProfileConfig ProfileConfig
	var raw rawProfileConfig
	if err := value.Decode(&raw); err != nil {
		return err
	}
	*c = ProfileConfig(raw)
	return nil
}

type Config struct {
	Tailcat *TailcatConfig `yaml:"tailcat"`
	// OmiAudio serves the Omi backend's audio protocol on its own listener (omiaudio.go).
	OmiAudio           *OmiAudioConfig `yaml:"omiAudio"`
	HealthCheckTimeout int             `yaml:"healthCheckTimeout"`
	// ProfileStateFile remembers the active profile across restarts: it is read
	// on startup and rewritten whenever the active profile changes. Empty
	// disables it, leaving hooks.on_startup.profile as the only source.
	ProfileStateFile string `yaml:"profileStateFile"`
	// ModelTogglesFile persists the per-model GPU toggle mode chosen in the
	// model detail view (standard, single_gpu or multi_model). It must live
	// in the -config-dir so it survives reloads and restarts. Empty disables
	// the detail-view control.
	ModelTogglesFile string `yaml:"modelTogglesFile"`
	// SavedContextsFile lists the chat contexts saved by name (POST
	// /api/ctx/save) so they survive an Argos restart. Empty keeps the list in
	// memory only; the cache files themselves are llama-server's.
	SavedContextsFile string `yaml:"savedContextsFile"`
	// SlotSavePath adds --slot-save-path PATH to every llama-server model
	// that does not set its own, so each model can save and load chat
	// contexts. The folder must exist and be writable inside the llama.cpp
	// container. Empty leaves commands as written.
	SlotSavePath string `yaml:"slotSavePath"`
	// ImageGalleryDir keeps what the Images page makes (one file per result
	// and a JSON file with its prompt, seed, settings and stars). Empty uses
	// an "images" folder next to ARGOS_DB (/data/images in the image).
	ImageGalleryDir    string            `yaml:"imageGalleryDir"`
	LogRequests        bool              `yaml:"logRequests"`
	LogLevel           string            `yaml:"logLevel"`
	LogTimeFormat      string            `yaml:"logTimeFormat"`
	LogToStdout        string            `yaml:"logToStdout"`
	MetricsMaxInMemory int               `yaml:"metricsMaxInMemory"`
	CaptureBuffer      int               `yaml:"captureBuffer"`
	Store              *Store            `yaml:"store"`
	UI                 UIConfig          `yaml:"ui"`
	Performance        PerformanceConfig `yaml:"performance"`
	GlobalTTL          int               `yaml:"globalTTL"`
	UnloadTimeout      int               `yaml:"unloadTimeout"`

	Models    map[string]ModelConfig    `yaml:"models"` /* key is model ID */
	Profiles  map[string]ProfileConfig  `yaml:"profiles"`
	Selectors map[string]SelectorConfig `yaml:"selectors"`

	// GlobalConcurrencyLimit caps the number of inference requests served at
	// once across all models. 0 (default) means no limit. See issue #1086.
	GlobalConcurrencyLimit int `yaml:"globalConcurrencyLimit"`

	// routing is the canonical source for swap/scheduling configuration.
	// New code must read Routing, never the backwards-compat fields below.
	Routing RoutingConfig `yaml:"routing"`

	// Groups and Matrix are permanent backwards-compat input fields for the
	// legacy top-level `groups:`/`matrix:` keys. They are normalized into
	// Routing by LoadConfigFromReader. New code must not read them directly.
	Groups map[string]GroupConfig `yaml:"groups"` /* key is group ID */
	Matrix *MatrixConfig          `yaml:"matrix"`

	// for key/value replacements in model's cmd, cmdStop, proxy, checkEndPoint
	Macros MacroList `yaml:"macros"`

	// map aliases to actual model IDs
	aliases map[string]string

	// automatic port assignments
	StartPort int `yaml:"startPort"`

	// Ports is the port each model's ${PORT} resolved to. Not configuration:
	// a reload passes it back so running models keep their ports.
	Ports map[string]int `yaml:"-" json:"-"`

	// hooks, see: #209
	Hooks HooksConfig `yaml:"hooks"`

	// send loading state in reasoning
	SendLoadingState bool `yaml:"sendLoadingState"`

	// DisableKeepAlives is every model's default for disableKeepAlives.
	DisableKeepAlives bool `yaml:"disableKeepAlives"`

	// present aliases to /v1/models OpenAI API listing
	IncludeAliasesInList bool `yaml:"includeAliasesInList"`

	// support API keys, see issue #433, #50, #251
	RequiredAPIKeys []string `yaml:"apiKeys"`

	// upstream controls behaviour of the /upstream passthrough endpoint
	Upstream UpstreamConfig `yaml:"upstream"`

	// ModelScan configures directory-based model auto-discovery. See
	// internal/modelscan. Local fork addition, not upstream Argos.
	ModelScan ModelScanConfig `yaml:"modelScan"`

	// Odysseus wires Argos to an Odysseus instance so Odysseus can own a
	// model's launch command while Argos owns the process. See
	// internal/odysseus. Local fork addition, not upstream Argos.
	Odysseus *OdysseusConfig `yaml:"odysseus"`

	// tailcatEnabled records whether this process started a Tailcat listener.
	// It is runtime state, not user configuration, so it must never appear in
	// rendered configuration output.
	tailcatEnabled bool
}

// SetTailcatEnabled records whether this process has a Tailcat listener.
// main owns this startup-only setting from -listen-tailcat.
func (c *Config) SetTailcatEnabled(enabled bool) {
	c.tailcatEnabled = enabled
}

// TailcatEnabled reports whether this process has a Tailcat listener.
func (c Config) TailcatEnabled() bool {
	return c.tailcatEnabled
}

// RoutingConfig is the canonical, normalized routing/scheduling configuration.
type RoutingConfig struct {
	Scheduler SchedulerConfig `yaml:"scheduler"`
	Router    RouterConfig    `yaml:"router"`
}

type SchedulerConfig struct {
	Use      string            `yaml:"use"` // default "fifo"
	Settings SchedulerSettings `yaml:"settings"`
}

type SchedulerSettings struct {
	Fifo FifoConfig `yaml:"fifo"`
}

type FifoConfig struct {
	Priority map[string]int `yaml:"priority"` // model ID -> priority, default 0
}

type RouterConfig struct {
	Use      string         `yaml:"use"` // "group" (default) | "matrix" | "pool"
	Settings RouterSettings `yaml:"settings"`
}

type RouterSettings struct {
	Groups map[string]GroupConfig `yaml:"groups"`
	Matrix *MatrixConfig          `yaml:"matrix"`
	Pool   PoolConfig             `yaml:"pool"`
}

// PoolConfig configures the pool router. Every model belongs to one shared
// pool and models load side by side while their VRAM fits; eviction only
// happens when a new model does not fit.
type PoolConfig struct {
	// VRAMGiB is the pool's total VRAM budget. 0 detects it from the GPUs at
	// startup (the sum of every card's total VRAM).
	VRAMGiB float64 `yaml:"vramGiB"`

	// Reserve turns the VRAM reserve on: reserveGiB kept free across this
	// machine's cards, and each GPU node's own reserve (ARGOS_NODE_RESERVE_GIB)
	// on its cards. Off by default: every card offers all of its VRAM, and the
	// live readings of what other processes use still count against it.
	Reserve bool `yaml:"reserve"`

	// ReserveGiB is kept free for KV cache growth, compute buffers and other
	// processes, when reserve is on. Default 2 then; 0 while reserve is off.
	ReserveGiB float64 `yaml:"reserveGiB"`

	// ProtectSeconds shields recently used models: a model that served a
	// request within this window is evicted only when nothing else can make
	// room. Default 600.
	ProtectSeconds int `yaml:"protectSeconds"`

	// ProtectWaits makes the protection hold: a request for another model
	// waits rather than unload a model used within ProtectSeconds, so a chat
	// or agent that pauses between prompts does not lose its model (and its
	// prompt cache) to a reload. Go next on Schedule -> Live sends a waiting
	// request on anyway. Default true; false only orders evictions.
	ProtectWaits *bool `yaml:"protectWaits"`

	// ProtectWaitSeconds is how long that wait lasts once the protected model is
	// idle: the gap a chat or agent leaves between its prompts. A request for
	// another model waits for at most this long after the protected model's last
	// prompt, then it may unload it. Default 15; 0 waits the whole
	// ProtectSeconds.
	ProtectWaitSeconds *int `yaml:"protectWaitSeconds"`

	// MaxWaitSeconds ends the protection for a request that has waited this
	// long, however busy the protected model keeps: it finishes the prompt it is
	// on, new prompts for it queue behind the request, and the request's model
	// loads. Default 60; 0 lets the protection hold as long as the model is used.
	MaxWaitSeconds *int `yaml:"maxWaitSeconds"`

	// Persistent lists models that are never evicted to make room for another
	// model. They still stop on TTL, unload or shutdown.
	Persistent []string `yaml:"persistent"`

	// Cards lists each GPU's VRAM in GiB, numbered from 0 the way
	// HIP_VISIBLE_DEVICES numbers them. Empty detects the cards at startup
	// when vramGiB is 0. It replaces vramGiB; set one or the other.
	Cards []float64 `yaml:"cards"`

	// Placement is "auto" (default) or "off". Auto puts each model on the
	// card, or cards, with room and sets HIP_VISIBLE_DEVICES when the model
	// starts. It needs per-card sizes, from cards or from detection. Off
	// plans by total VRAM only and leaves HIP_VISIBLE_DEVICES alone.
	Placement string `yaml:"placement"`

	// Sizes maps a model ID to its VRAM in GiB. It lives here, not under
	// models.*.vram, so a separate config file can supply sizes without
	// redefining the models (a model defined in two sources is an error).
	// models.*.vram wins over this when both are set; either wins over the
	// estimate from the model file.
	Sizes map[string]float64 `yaml:"sizes"`

	// AnswerFirst keeps a chat that is answering at full speed: a long new
	// prompt for one of these models waits while another chat on the same
	// model is generating, because llama.cpp would read that prompt in the
	// same batches and the answer would drop to a token or two a second.
	AnswerFirst AnswerFirstConfig `yaml:"answerFirst"`

	// OneAtATime lists models that get one request at a time: the rest wait
	// in Argos, in order. Two chats on a model each run at the speed one has
	// alone, one after the other; with -np 2 each still keeps its own slot's
	// cache. It replaces answer first for these models.
	OneAtATime []string `yaml:"oneAtATime"`

	// ShareGuard holds a model's new request while another model on the same
	// GPU is answering, when that other model was seen (in its log) to slow
	// down a lot beside it.
	ShareGuard ShareGuardConfig `yaml:"shareGuard"`

	// BusyGuard steers new models away from a card whose compute something
	// else keeps busy (another app, a game, ComfyUI), read live from
	// rocm-smi, nvidia-smi or sysfs. VRAM alone misses a card with little
	// memory in use and 100% compute busy.
	BusyGuard BusyGuardConfig `yaml:"busyGuard"`
	// HoldBack skips a hot or overloaded PC for "auto" models (see HoldBackConfig).
	HoldBack HoldBackConfig `yaml:"holdBack"`

	// DipGuard holds a new chat for a model that already answers other chats
	// at once (--parallel 2 or more) when each chat's answer speed has dropped,
	// or was seen to drop, too far below its speed alone. VRAM says a model
	// can take more chats; only the speed of the ones it has says whether it
	// should.
	DipGuard DipGuardConfig `yaml:"dipGuard"`

	// Rules are scheduling rules for chosen models and apps (ScheduleRule).
	Rules []ScheduleRule `yaml:"rules"`

	// AutoHold lets the pool decide by itself whether to hold a model.
	AutoHold AutoHoldConfig `yaml:"autoHold"`

	// Timezone is the IANA name the rules' hours are in, such as
	// America/Detroit. Empty is Argos's own clock, which is UTC in most
	// containers.
	Timezone string `yaml:"timezone"`

	// CPUFallback lists models that run on the CPU when they do not fit on
	// the GPUs beside what is loaded, instead of unloading it: small helpers
	// such as the assistant's chat and embedding models. They are started
	// with every GPU hidden, so llama.cpp finds none and runs on the CPU.
	CPUFallback []string `yaml:"cpuFallback"`

	// Nodes says which machines each model may run on: this one ("local")
	// and other PCs that run argos-node and connect to this Argos. A model
	// runs on the first machine in its list where it fits, never split
	// across machines. Default: every model on this machine only.
	Nodes PoolNodesConfig `yaml:"nodes"`
}

// AutoHoldConfig is auto mode. A model that is in heavy use (HotRequests
// requests in the last HotMinutes) is held on its GPUs: other work uses
// another GPU with room, else waits, and is turned away after GiveUpSeconds.
// A quiet model is unloaded when another request needs its room, after it has
// been idle IdleSeconds or twice its load time (the longer, at most 5
// minutes), and its chats are saved first when it has --slot-save-path.
type AutoHoldConfig struct {
	Enabled bool `yaml:"enabled"`

	// HotRequests in HotMinutes make a model busy. Low priority requests do
	// not count. Defaults 5 and 10.
	HotRequests int `yaml:"hotRequests"`
	HotMinutes  int `yaml:"hotMinutes"`

	// IdleSeconds is the shortest a quiet model stays loaded after its last
	// request while another request wants its room. Default 60.
	IdleSeconds *int `yaml:"idleSeconds"`

	// GiveUpSeconds is how long a request waits for a held model before it is
	// answered 429. Default 300; 0 waits without limit.
	GiveUpSeconds *int `yaml:"giveUpSeconds"`
}

// ScheduleRule says how the pool treats some requests. A request matches when
// its model is in Models and its app is in Apps; an empty list matches any,
// and at least one of the two is set.
type ScheduleRule struct {
	Name string `yaml:"name"`

	// Models by ID or alias.
	Models []string `yaml:"models"`

	// Apps by API key name or X-Argos-App.
	Apps []string `yaml:"apps"`

	// KeepMinutes keeps a model that served a matching request on its GPUs
	// for this long after the last one: a request that matches no keep rule
	// does not unload it. It loads elsewhere when a GPU has room, else waits.
	// 0 keeps nothing.
	KeepMinutes int `yaml:"keepMinutes"`

	// SaveContext saves the model's chats (llama-server slots) when it is
	// unloaded for another model, and loads them back at its next start.
	// Needs --slot-save-path.
	SaveContext bool `yaml:"saveContext"`

	// From and To, as HH:MM, are the only hours a matching request may load a
	// model; they may cross midnight. Empty is any hour. A model already
	// loaded serves it at any hour.
	From string `yaml:"from"`
	To   string `yaml:"to"`

	// LowPriorityOnly holds only low priority requests to From and To.
	LowPriorityOnly bool `yaml:"lowPriorityOnly"`
}

// Matches reports whether a request for model from client ("key:NAME|APP" or
// "ip:ADDR|APP", see router.ClientOf) falls under the rule.
func (r ScheduleRule) Matches(model, client string) bool {
	if len(r.Models) == 0 && len(r.Apps) == 0 {
		return false
	}
	if len(r.Models) > 0 && !slices.Contains(r.Models, model) {
		return false
	}
	if len(r.Apps) == 0 {
		return true
	}
	head, app, _ := strings.Cut(client, "|")
	key, isKey := strings.CutPrefix(head, "key:")
	for _, a := range r.Apps {
		if a = strings.TrimSpace(a); a != "" && (strings.EqualFold(a, app) || (isKey && strings.EqualFold(a, key))) {
			return true
		}
	}
	return false
}

// Open reports whether the rule lets a model load at t.
func (r ScheduleRule) Open(t time.Time, timezone string) bool {
	from, err1 := time.Parse("15:04", r.From)
	to, err2 := time.Parse("15:04", r.To)
	if err1 != nil || err2 != nil {
		return true
	}
	if timezone != "" {
		if loc, err := time.LoadLocation(timezone); err == nil {
			t = t.In(loc)
		}
	}
	now := t.Hour()*60 + t.Minute()
	a, b := from.Hour()*60+from.Minute(), to.Hour()*60+to.Minute()
	if a <= b {
		return now >= a && now < b
	}
	return now >= a || now < b
}

// PoolNodesConfig is the pool's machine lists.
type PoolNodesConfig struct {
	// Default is the machines a model not listed in Models may use, in
	// order: "local", a node's name, or "*" for every connected node.
	// Default [local].
	Default []string `yaml:"default"`

	// Models gives a model (by ID or alias) its own list.
	Models map[string][]string `yaml:"models"`

	// PrefsFile remembers the picks made on the Nodes page (a JSON file in
	// the -config-dir). A pick there wins over Models and Default. Empty
	// keeps picks until the next restart.
	PrefsFile string `yaml:"prefsFile"`

	// Launchers says which node's GPUs a remote-llama backend uses, by node:
	// {pc2: [pc2rocm]} means a command "remote-llama pc2rocm ..." runs on
	// pc2. Taking pc2 offline then stops those commands too. A backend with
	// the node's own name needs no entry.
	Launchers map[string][]string `yaml:"launchers"`
}

// MachinesFor is the configured list of machines for a model, before any
// pick from the Nodes page.
func (p PoolConfig) MachinesFor(model string) []string {
	if m, ok := p.Nodes.Models[model]; ok && len(m) > 0 {
		return m
	}
	if len(p.Nodes.Default) > 0 {
		return p.Nodes.Default
	}
	return []string{"local"}
}

// ShareGuardConfig is the pool's share guard.
type ShareGuardConfig struct {
	Enabled bool `yaml:"enabled"`
	// MaxSlowdownPercent: a model that answers more than this much slower
	// beside another is protected from it. Default 50.
	MaxSlowdownPercent int `yaml:"maxSlowdownPercent"`
	// MaxWaitSeconds is how long a request waits at most. Default 120.
	MaxWaitSeconds int `yaml:"maxWaitSeconds"`
}

// HoldBackConfig lets "auto" placement skip a PC that is running hot or
// flat out, so the next PC in priority gets the model instead. A held-back
// PC is still used when no other PC has room.
type HoldBackConfig struct {
	// Enabled: nil means on.
	Enabled *bool `yaml:"enabled"`
	// TempC: a card at or above this (edge temperature) holds its PC back.
	// Default 80.
	TempC float64 `yaml:"tempC"`
	// CPUPercent and RAMPercent: a PC whose CPU or RAM use is at or above
	// these is held back. Defaults 90 and 92.
	CPUPercent float64 `yaml:"cpuPercent"`
	RAMPercent float64 `yaml:"ramPercent"`
}

// On reports whether hold-back is on (the default).
func (h HoldBackConfig) On() bool { return h.Enabled == nil || *h.Enabled }

// Limits are the thresholds with defaults filled in.
func (h HoldBackConfig) Limits() (tempC, cpuPct, ramPct float64) {
	tempC, cpuPct, ramPct = h.TempC, h.CPUPercent, h.RAMPercent
	if tempC <= 0 {
		tempC = 80
	}
	if cpuPct <= 0 {
		cpuPct = 90
	}
	if ramPct <= 0 {
		ramPct = 92
	}
	return
}

// BusyGuardConfig is the pool's busy guard.
type BusyGuardConfig struct {
	// Enabled: nil means on.
	Enabled *bool `yaml:"enabled"`
	// MinBusyPercent: a card busy at least this much (the lowest of its
	// last readings, taken while no Argos model on it was working) counts as
	// busy with other work. Default 50.
	MinBusyPercent int `yaml:"minBusyPercent"`
}

// On reports whether the busy guard is on (the default).
func (b BusyGuardConfig) On() bool { return b.Enabled == nil || *b.Enabled }

const BusyGuardDefaultMinBusyPercent = 50

// DipGuardConfig is the pool's dip guard.
type DipGuardConfig struct {
	// Enabled: nil means on.
	Enabled *bool `yaml:"enabled"`
	// MaxDipPercent: each chat may answer at most this much slower than the
	// model alone; a new chat that would take it further waits. Default 50.
	MaxDipPercent int `yaml:"maxDipPercent"`
	// MinChats always run together, however slow: the guard only holds a
	// chat once this many are answering already. Default 1.
	MinChats int `yaml:"minChats"`
	// MaxWaitSeconds is how long a chat waits at most before it goes anyway.
	// Default 60.
	MaxWaitSeconds int `yaml:"maxWaitSeconds"`
}

// On reports whether the dip guard is on (the default).
func (d DipGuardConfig) On() bool { return d.Enabled == nil || *d.Enabled }

// Keep is the share of its speed alone each chat must keep (0.5 for 50%).
func (d DipGuardConfig) Keep() float64 {
	dip := d.MaxDipPercent
	if dip <= 0 || dip > 99 {
		dip = DipGuardDefaultMaxDipPercent
	}
	return 1 - float64(dip)/100
}

// Min is MinChats with its default.
func (d DipGuardConfig) Min() int {
	if d.MinChats > 0 {
		return d.MinChats
	}
	return DipGuardDefaultMinChats
}

// Wait is MaxWaitSeconds with its default.
func (d DipGuardConfig) Wait() time.Duration {
	if d.MaxWaitSeconds > 0 {
		return time.Duration(d.MaxWaitSeconds) * time.Second
	}
	return DipGuardDefaultMaxWaitSeconds * time.Second
}

const (
	DipGuardDefaultMaxDipPercent  = 50
	DipGuardDefaultMinChats       = 1
	DipGuardDefaultMaxWaitSeconds = 60
)

const (
	ShareGuardDefaultMaxSlowdownPercent = 50
	ShareGuardDefaultMaxWaitSeconds     = 120
)

// OneAtATimeFor reports whether a model gets one request at a time.
func (p PoolConfig) OneAtATimeFor(model string) bool {
	for _, m := range p.OneAtATime {
		if m == model {
			return true
		}
	}
	return false
}

// AnswerFirstConfig is the pool's answer-first setting.
type AnswerFirstConfig struct {
	// Models it applies to, by ID or alias. Empty turns it off.
	Models []string `yaml:"models"`

	// MinPromptTokens is the shortest new prompt part that waits; shorter
	// ones (a turn of a conversation the model already has cached) go
	// straight through. Estimated from the request at about four bytes a
	// token. Default 4000.
	MinPromptTokens int `yaml:"minPromptTokens"`

	// MaxWaitSeconds is how long a prompt waits at most before it goes
	// anyway. Default 300.
	MaxWaitSeconds int `yaml:"maxWaitSeconds"`

	// Auto applies answer first to every model whose command serves several
	// chats at once (--parallel 2 or more), not only the Models listed.
	// Default true; false: only the Models listed.
	Auto *bool `yaml:"auto"`

	// StallSeconds: once a model's prompt reading speed is measured (from its
	// log), a new prompt part waits only when reading it would slow the
	// answering chats for longer than this. Until then MinPromptTokens
	// decides. Default 3.
	StallSeconds float64 `yaml:"stallSeconds"`

	// AutoMaxWaitSeconds is MaxWaitSeconds for the models Auto adds: they did
	// not ask for it, so a prompt waits less. Default 20.
	AutoMaxWaitSeconds int `yaml:"autoMaxWaitSeconds"`
}

// AnswerFirstDefaultStallSeconds and AnswerFirstDefaultAutoMaxWaitSeconds
// apply when answerFirst leaves them unset.
const (
	AnswerFirstDefaultStallSeconds       = 3.0
	AnswerFirstDefaultAutoMaxWaitSeconds = 20
)

// AutoOn reports whether answer first also covers every --parallel model.
func (a AnswerFirstConfig) AutoOn() bool { return a.Auto == nil || *a.Auto }

// Stall is StallSeconds with its default.
func (a AnswerFirstConfig) Stall() float64 {
	if a.StallSeconds > 0 {
		return a.StallSeconds
	}
	return AnswerFirstDefaultStallSeconds
}

// MinTokens is MinPromptTokens with its default.
func (a AnswerFirstConfig) MinTokens() int {
	if a.MinPromptTokens > 0 {
		return a.MinPromptTokens
	}
	return AnswerFirstDefaultMinPromptTokens
}

// WaitFor is how long a prompt for a model waits at most: MaxWaitSeconds for
// a model listed, AutoMaxWaitSeconds for one Auto added.
func (a AnswerFirstConfig) WaitFor(listed bool) time.Duration {
	if listed { // as configured: loading fills in the default (pool.go)
		return time.Duration(a.MaxWaitSeconds) * time.Second
	}
	if a.AutoMaxWaitSeconds > 0 {
		return time.Duration(a.AutoMaxWaitSeconds) * time.Second
	}
	return AnswerFirstDefaultAutoMaxWaitSeconds * time.Second
}

// AnswerFirstDefaultMinPromptTokens and AnswerFirstDefaultMaxWaitSeconds apply
// when answerFirst leaves them unset.
const (
	AnswerFirstDefaultMinPromptTokens = 4000
	AnswerFirstDefaultMaxWaitSeconds  = 300
)

// Applies reports whether answer-first holds prompts for this model ID.
func (a AnswerFirstConfig) Applies(model string) bool {
	for _, m := range a.Models {
		if m == model {
			return true
		}
	}
	return false
}

// PoolDefaultReserveGiB applies when reserve is on and reserveGiB is unset;
// PoolDefaultProtectSeconds when protectSeconds is unset.
const (
	PoolDefaultReserveGiB     = 2
	PoolDefaultProtectSeconds = 600
)

// PoolDefaultProtectWait and PoolDefaultMaxWait apply when protectWaitSeconds
// and maxWaitSeconds are unset.
const (
	PoolDefaultProtectWait = 15 * time.Second
	PoolDefaultMaxWait     = 60 * time.Second
)

func (c *Config) RealModelName(search string) (string, bool) {
	if _, found := c.Models[search]; found {
		return search, true
	} else if name, found := c.aliases[search]; found {
		return name, found
	} else {
		return "", false
	}
}

func (c *Config) FindConfig(modelName string) (ModelConfig, string, bool) {
	if realName, found := c.RealModelName(modelName); !found {
		return ModelConfig{}, "", false
	} else {
		return c.Models[realName], realName, true
	}
}

// ResolveBaseModel resolves a model ID or alias without applying profiles.
func (c *Config) ResolveBaseModel(search string) (string, bool) {
	return c.RealModelName(search)
}

func LoadConfig(path string) (Config, error) {
	file, err := os.Open(path)
	if err != nil {
		return Config{}, err
	}
	defer file.Close()
	return LoadConfigFromReader(file)
}

// rewrites the yaml to include a default group with any orphaned models
func AddDefaultGroupToConfig(config Config) Config {

	if config.Groups == nil {
		config.Groups = make(map[string]GroupConfig)
	}

	defaultGroup := GroupConfig{
		Swap:      true,
		Exclusive: true,
		Members:   []string{},
	}
	// if groups is empty, create a default group and put
	// all models into it
	if len(config.Groups) == 0 {
		for modelName := range config.Models {
			defaultGroup.Members = append(defaultGroup.Members, modelName)
		}
	} else {
		// iterate over existing group members and add non-grouped models into the default group
		for modelName := range config.Models {
			foundModel := false
		found:
			// search for the model in existing groups
			for _, groupConfig := range config.Groups {
				for _, member := range groupConfig.Members {
					if member == modelName {
						foundModel = true
						break found
					}
				}
			}

			if !foundModel {
				defaultGroup.Members = append(defaultGroup.Members, modelName)
			}
		}
	}

	sort.Strings(defaultGroup.Members) // make consistent ordering for testing
	config.Groups[DEFAULT_GROUP_ID] = defaultGroup

	return config
}
