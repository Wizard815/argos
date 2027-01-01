// Package modelscan implements directory scanning that turns .gguf files
// found on disk into a generated Argos `models:` YAML fragment, so a
// large, frequently-changing model directory does not need to be hand
// maintained in config.yaml.
//
// The generated fragment is written to its own file inside the process's
// --config-dir. It is never merged into the user's hand-written config.yaml
// directly; Argos's own -config-dir merge (internal/config/merge.go)
// combines it with the rest of the configuration, and (when -watch-config is
// enabled) the existing poll-based config watcher picks up the change and
// hot-reloads automatically. This package does not trigger a reload itself.
package modelscan

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Options configures a scan.
type Options struct {
	// Dirs are the directories to scan, recursively, for model files.
	Dirs []string

	// Extensions are the file extensions to treat as models, e.g. []string{".gguf"}.
	// Defaults to []string{".gguf"} when empty.
	Extensions []string

	// CmdTemplate is the ModelConfig.Cmd value to use for every discovered
	// model, with the literal substring "${MODEL_PATH}" replaced by the
	// model's absolute file path. Any Argos macro such as "${PORT}" or
	// a user-defined macro name is left untouched, so it is still resolved
	// by Argos itself at process-launch time.
	CmdTemplate string

	// NamePrefix is prepended to every generated model ID, e.g. "local-".
	NamePrefix string

	// OutputPath is the file to write. It must live inside the directory
	// passed as -config-dir so Argos's config-dir merge (and, with
	// -watch-config, its file watcher) picks it up.
	OutputPath string

	// NamePattern, when non-empty, is a case-insensitive regular expression
	// tested against each candidate file's full path. Only matching files
	// are included in this scan. Used by a config.ModelScanGroup to pick
	// out its own files (e.g. embedding GGUFs) from a directory tree it
	// otherwise shares with another scan target.
	NamePattern string

	// ExcludePatterns are case-insensitive regular expressions tested
	// against each candidate file's full path; a file matching any of them
	// is skipped. Used by the primary scan to exclude files a
	// config.ModelScanGroup's own NamePattern has already claimed, so a
	// shared directory tree doesn't register the same file twice under two
	// different (and possibly conflicting) CmdTemplates.
	ExcludePatterns []string

	// Env is the ModelConfig.Env list written onto every model this scan
	// produces. Lets a scan target set per-model environment (e.g.
	// "HIP_VISIBLE_DEVICES=0" to pin a group of models to one GPU) without
	// hand-writing every model entry. Matches Argos's own Env format:
	// a plain "KEY=value" list, appended to the container's environment.
	Env []string

	// TTL is the ModelConfig.UnloadAfter value (seconds) written onto every
	// model this scan produces. A pointer so that "not set" is
	// distinguishable from 0: Argos treats ttl: 0 as "never unload
	// this model", while -1 means "use globalTTL", so an unset TTL must not
	// be written as either.
	TTL *int
}

// generatedModel mirrors the subset of config.ModelConfig fields this
// package writes, kept local to avoid an import of internal/config (which
// would otherwise be a natural dependency, but pulls in the full config
// validation/macro package for no benefit here — this package writes only
// cmd unless a scan target asks for more, so a small local struct with
// matching yaml tags is enough and keeps modelscan buildable/testable
// independent of config).
//
// The yaml tags must stay in sync with config.ModelConfig's tags for the
// fields named here, since Argos parses the generated file with that
// struct.
type generatedModel struct {
	Cmd      string         `yaml:"cmd"`
	Env      []string       `yaml:"env,omitempty"`
	TTL      *int           `yaml:"ttl,omitempty"`
	Metadata map[string]any `yaml:"metadata,omitempty"`
}

// BaseModelKey marks a model the scan found on disk (a base model), so the
// server can keep it out of the public model list until a profile is made
// for it or it is listed by hand.
const BaseModelKey = "argos_base_model"

type generatedFile struct {
	Models map[string]generatedModel `yaml:"models"`
}

var nonAlnum = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// sanitizeName turns a filename (without extension) into a safe model ID:
// lowercase, alphanumeric/dot/dash/underscore only, no leading/trailing dash.
func sanitizeName(base string) string {
	name := strings.ToLower(base)
	name = nonAlnum.ReplaceAllString(name, "-")
	name = strings.Trim(name, "-")
	if name == "" {
		name = "model"
	}
	return name
}

// shardSuffix matches the "-NNNNN-of-MMMMM" tail llama.cpp writes on a split
// GGUF, capturing the shard index.
var shardSuffix = regexp.MustCompile(`(?i)-([0-9]+)-of-([0-9]+)$`)

// isNonFirstShard reports whether base (a filename without its extension) is a
// shard other than the first of a split GGUF. A split model is one model spread
// over several files: llama.cpp finds the remaining shards given the first, so
// any other shard registered as its own model produces an entry that can never
// load. Same reasoning as the helper-file skip in Scan.
func isNonFirstShard(base string) bool {
	m := shardSuffix.FindStringSubmatch(base)
	if m == nil {
		return false
	}
	return strings.TrimLeft(m[1], "0") != "1"
}

// Scan walks opts.Dirs recursively for files matching opts.Extensions,
// builds one models: entry per file (name collisions get a short suffix
// derived from the parent directory to disambiguate), and returns the
// rendered YAML bytes along with the sorted list of model IDs found.
// It does not write anything to disk; call Write separately.
func Scan(opts Options) ([]byte, []string, error) {
	exts := opts.Extensions
	if len(exts) == 0 {
		exts = []string{".gguf"}
	}
	extSet := make(map[string]struct{}, len(exts))
	for _, e := range exts {
		extSet[strings.ToLower(e)] = struct{}{}
	}

	if strings.TrimSpace(opts.CmdTemplate) == "" {
		return nil, nil, fmt.Errorf("modelscan: CmdTemplate must not be empty")
	}

	var namePattern *regexp.Regexp
	if strings.TrimSpace(opts.NamePattern) != "" {
		re, err := regexp.Compile("(?i)" + opts.NamePattern)
		if err != nil {
			return nil, nil, fmt.Errorf("modelscan: compiling NamePattern %q: %w", opts.NamePattern, err)
		}
		namePattern = re
	}
	excludePatterns := make([]*regexp.Regexp, 0, len(opts.ExcludePatterns))
	for _, p := range opts.ExcludePatterns {
		if strings.TrimSpace(p) == "" {
			continue
		}
		re, err := regexp.Compile("(?i)" + p)
		if err != nil {
			return nil, nil, fmt.Errorf("modelscan: compiling ExcludePatterns %q: %w", p, err)
		}
		excludePatterns = append(excludePatterns, re)
	}

	type found struct {
		id   string
		path string
	}
	var all []found
	seen := make(map[string]int) // id -> count, to disambiguate collisions

	for _, dir := range opts.Dirs {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			return nil, nil, fmt.Errorf("modelscan: resolving dir %q: %w", dir, err)
		}
		if _, err := os.Stat(absDir); err != nil {
			// A configured dir that doesn't exist (yet) is not fatal — skip it
			// so one bad/unmounted path doesn't take down the whole scan.
			continue
		}

		err = filepath.Walk(absDir, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				// a folder Argos may not read (lost+found), or a file that went
				// away meanwhile, must not hide every other model
				if path != absDir && (errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist)) {
					return filepath.SkipDir
				}
				return err
			}
			if info.IsDir() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if _, ok := extSet[ext]; !ok {
				return nil
			}
			base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))

			// Projectors (--mmproj) and MTP heads (-md) only work added onto
			// a main model: skip them so they don't show up as selectable
			// models of their own (see helpers.go).
			if IsHelperFile(path, base) {
				return nil
			}

			// Split GGUFs ("-00001-of-00003") are one model spread over
			// several files. llama.cpp finds the remaining shards from the
			// first, so registering a tail shard as its own model produces
			// an entry that can never load.
			if isNonFirstShard(base) {
				return nil
			}

			if namePattern != nil && !namePattern.MatchString(path) {
				return nil
			}
			for _, ex := range excludePatterns {
				if ex.MatchString(path) {
					return nil
				}
			}

			id := opts.NamePrefix + sanitizeName(base)

			if n, dup := seen[id]; dup {
				seen[id] = n + 1
				parent := sanitizeName(filepath.Base(filepath.Dir(path)))
				id = fmt.Sprintf("%s-%s-%d", id, parent, n+1)
			} else {
				seen[id] = 0
			}

			all = append(all, found{id: id, path: path})
			return nil
		})
		if err != nil {
			return nil, nil, fmt.Errorf("modelscan: walking %q: %w", absDir, err)
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].id < all[j].id })

	models := make(map[string]generatedModel, len(all))
	names := make([]string, 0, len(all))
	for _, f := range all {
		cmd := strings.ReplaceAll(opts.CmdTemplate, "${MODEL_PATH}", f.path)
		models[f.id] = generatedModel{
			Cmd:      cmd,
			Env:      opts.Env,
			TTL:      opts.TTL,
			Metadata: map[string]any{BaseModelKey: true},
		}
		names = append(names, f.id)
	}

	out := generatedFile{Models: models}
	var buf bytes.Buffer
	buf.WriteString("# Generated by modelscan — do not hand-edit, it will be overwritten\n" +
		"# on the next scan. Re-run the scan (POST /api/models/rescan) to refresh.\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(out); err != nil {
		return nil, nil, fmt.Errorf("modelscan: encoding yaml: %w", err)
	}
	enc.Close()

	return buf.Bytes(), names, nil
}

// WriteIfChanged writes data to opts.OutputPath, but only if the content
// differs from what's already there (or the file doesn't exist yet).
// Returns whether it wrote. Skipping a no-op write matters here: Argos's
// -watch-config watcher reloads on any file change, and a reload tears down
// and restarts every currently-running model process — so scanning on every
// /v1/models call must not cause a write (and therefore a restart of
// already-loaded models) when nothing on disk actually changed.
func WriteIfChanged(path string, data []byte) (bool, error) {
	existing, err := os.ReadFile(path)
	if err == nil && bytes.Equal(existing, data) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, fmt.Errorf("modelscan: creating output dir: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return false, fmt.Errorf("modelscan: writing %q: %w", path, err)
	}
	return true, nil
}
