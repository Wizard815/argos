package nodes

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// PCSettings is what differs when a model runs on one machine: llama-server
// flags that replace or add to its command there, and the VRAM it then needs.
// One profile can so run fast on a big card and leaner on a small one.
type PCSettings struct {
	// Flags are written as on the command line ("--n-cpu-moe 23
	// --no-mmproj-offload"). "!--mlock" takes a flag out.
	Flags string `json:"flags,omitempty"`
	// VRAMGiB is the room the model needs with those flags; 0 keeps the
	// model's own size.
	VRAMGiB float64 `json:"vram_gib,omitempty"`
}

func (s PCSettings) empty() bool { return strings.TrimSpace(s.Flags) == "" && s.VRAMGiB == 0 }

// flagAliases maps llama-server's short spellings to one name, so an override
// written one way replaces the command's flag written the other.
var flagAliases = map[string]string{
	"-ngl": "--n-gpu-layers", "--gpu-layers": "--n-gpu-layers",
	"-c": "--ctx-size", "-b": "--batch-size", "-ub": "--ubatch-size",
	"-np": "--parallel", "-ncmoe": "--n-cpu-moe", "-cmoe": "--cpu-moe",
	"-fa": "--flash-attn", "-ctk": "--cache-type-k", "-ctv": "--cache-type-v",
	"-ts": "--tensor-split", "-sm": "--split-mode", "-mg": "--main-gpu",
	"-ot": "--override-tensor", "-t": "--threads", "-tb": "--threads-batch",
	"-n": "--predict", "--n-predict": "--predict", "-dev": "--device",
	"-nkvo": "--no-kv-offload", "-kvu": "--kv-unified", "-cram": "--cache-ram",
	"-ctxcp": "--ctx-checkpoints", "-fit": "--fit", "-rea": "--reasoning",
	"-m": "--model", "-mm": "--mmproj", "-md": "--model-draft", "-p": "--port",
}

// negations: a flag and the one that turns it off replace each other.
var negations = map[string]string{
	"--no-mmproj-offload": "--mmproj-offload",
	"--no-mmap":           "--mmap",
	"--no-kv-offload":     "--kv-offload",
	"--no-warmup":         "--warmup",
	"--no-cont-batching":  "--cont-batching",
}

// fixedFlags name files or the port: the same on every machine. Argos looks
// for the model's files by them.
var fixedFlags = map[string]bool{"--model": true, "--mmproj": true, "--model-draft": true, "--lora": true,
	"--lora-scaled": true, "--control-vector": true, "--port": true, "--host": true}

func flagName(tok string) string {
	name, _, _ := strings.Cut(tok, "=")
	if full, ok := flagAliases[name]; ok {
		name = full
	}
	if pos, ok := negations[name]; ok {
		return pos
	}
	return name
}

var negativeNumber = regexp.MustCompile(`^-[0-9.]`)

func isFlag(tok string) bool {
	return len(tok) > 1 && strings.HasPrefix(tok, "-") && !negativeNumber.MatchString(tok)
}

// flagGroups splits words into the leading program words and one group per
// flag: the flag and the values after it.
func flagGroups(words []string) (head []string, groups [][]string) {
	for _, w := range words {
		switch {
		case isFlag(w) || strings.HasPrefix(w, "!-"):
			groups = append(groups, []string{w})
		case len(groups) == 0:
			head = append(head, w)
		default:
			groups[len(groups)-1] = append(groups[len(groups)-1], w)
		}
	}
	return head, groups
}

// ApplyFlags returns argv with the override words applied: a flag argv has is
// replaced in place, a new one is added at the end, "!flag" removes it.
func ApplyFlags(argv, override []string) []string {
	if len(override) == 0 {
		return argv
	}
	head, groups := flagGroups(argv)
	_, over := flagGroups(override)
	for _, o := range over {
		drop := strings.HasPrefix(o[0], "!")
		name := flagName(strings.TrimPrefix(o[0], "!"))
		at := -1
		kept := groups[:0:0]
		for _, g := range groups {
			if flagName(g[0]) == name {
				if at < 0 {
					at = len(kept)
				}
				continue
			}
			kept = append(kept, g)
		}
		groups = kept
		if drop {
			continue
		}
		if at < 0 {
			at = len(groups)
		}
		groups = slices.Insert(groups, at, o)
	}
	out := slices.Clone(head)
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// CheckOverride refuses override words that are not flags, or that name a
// file or the port.
func CheckOverride(words []string) error {
	head, groups := flagGroups(words)
	if len(head) > 0 {
		return fmt.Errorf("%q is not a flag: write the settings as on the command line, e.g. --n-cpu-moe 23", head[0])
	}
	for _, g := range groups {
		if fixedFlags[flagName(strings.TrimPrefix(g[0], "!"))] {
			return fmt.Errorf("%s cannot differ between PCs: model files and the port are the same everywhere", g[0])
		}
	}
	return nil
}

func (s PCSettings) check() error {
	if s.VRAMGiB < 0 || s.VRAMGiB > 4096 {
		return fmt.Errorf("vram_gib must be from 0 to 4096")
	}
	return CheckOverride(strings.Fields(s.Flags))
}

var spreadCopy = regexp.MustCompile(`--mm[0-9]+$`)

// PC is what differs for model on machine ("local" or a node).
func (r *Registry) PC(model, machine string) PCSettings {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if s, ok := r.perPC[model][machine]; ok {
		return s
	}
	// a copy of a model that runs on several PCs at once is <model>--mm<n>
	return r.perPC[spreadCopy.ReplaceAllString(model, "")][machine]
}

// PCAll is model's settings by machine.
func (r *Registry) PCAll(model string) map[string]PCSettings {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return maps.Clone(r.perPC[model])
}

// SetPC sets what differs for model on machine; empty settings remove it.
// Saved with the picks.
func (r *Registry) SetPC(model, machine string, s PCSettings) error {
	s.Flags = strings.TrimSpace(s.Flags)
	if machine != Local && !ValidName(machine) {
		return fmt.Errorf("%q cannot name a machine: use %q or a node name", machine, Local)
	}
	if strings.ContainsAny(s.Flags, "\r\n") {
		s.Flags = strings.Join(strings.Fields(s.Flags), " ")
	}
	if err := s.check(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.empty() {
		delete(r.perPC[model], machine)
		if len(r.perPC[model]) == 0 {
			delete(r.perPC, model)
		}
	} else {
		if r.perPC[model] == nil {
			r.perPC[model] = map[string]PCSettings{}
		}
		r.perPC[model][machine] = s
	}
	return r.saveLocked()
}
