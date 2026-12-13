// Package comfy turns OpenAI-style image requests into ComfyUI jobs.
//
// A template is a ComfyUI workflow saved in API format ("Export (API)" in
// ComfyUI) with placeholders such as "{{prompt}}" in its inputs, plus the
// defaults for every placeholder. Callers only ever send values: a caller can
// never send a workflow of its own, because ComfyUI custom nodes run Python
// and a free-form workflow would hand that to anyone with an Argos key.
package comfy

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Kind says what a template makes.
type Kind string

const (
	KindImage Kind = "image"
	KindMesh  Kind = "mesh"
)

// Template is one saved workflow.
type Template struct {
	// Name is the model name callers use (the file name without .json).
	Name string `json:"-"`
	Kind Kind   `json:"kind"`
	// Label is the plain name people see ("Pixel art"); the page falls back
	// to Name.
	Label       string         `json:"label"`
	Description string         `json:"description"`
	Defaults    map[string]any `json:"defaults"`
	// OutputNode limits the result to one node's files (for workflows that
	// also save a preview or an untextured mesh). Empty = every saved file.
	OutputNode string `json:"output_node"`
	// PreviewNode names a node whose first image goes back as a preview
	// next to a mesh (the picture the mesh was made from).
	PreviewNode string                    `json:"preview_node"`
	Workflow    map[string]map[string]any `json:"workflow"`

	vars []string // every placeholder the workflow uses
}

// builtins are the variables a request may always set. width and height come
// from "size"; image is the uploaded file name.
var builtins = map[string]bool{
	"prompt": true, "negative": true, "seed": true, "width": true, "height": true,
	"steps": true, "cfg": true, "image": true,
}

var placeholder = regexp.MustCompile(`\{\{([a-z][a-z0-9_]*)\}\}`)

// LoadTemplate reads and checks one template file.
func LoadTemplate(path string) (*Template, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	t, err := ParseTemplate(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	t.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	return t, nil
}

// ParseTemplate checks a template: a known kind, a workflow in API format,
// and a default (or a builtin) for every placeholder.
func ParseTemplate(data []byte) (*Template, error) {
	var t Template
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("not a template: %w", err)
	}
	if t.Kind == "" {
		t.Kind = KindImage
	}
	if t.Kind != KindImage && t.Kind != KindMesh {
		return nil, fmt.Errorf("kind %q: use image or mesh", t.Kind)
	}
	if len(t.Workflow) == 0 {
		return nil, fmt.Errorf("no workflow: save it from ComfyUI with Export (API) and put it under \"workflow\"")
	}
	if t.Defaults == nil {
		t.Defaults = map[string]any{}
	}
	seen := map[string]bool{}
	for id, node := range t.Workflow {
		if _, ok := node["class_type"].(string); !ok {
			return nil, fmt.Errorf("node %s has no class_type: this looks like a UI workflow, use Export (API)", id)
		}
		walkStrings(node["inputs"], func(s string) {
			for _, m := range placeholder.FindAllStringSubmatch(s, -1) {
				seen[m[1]] = true
			}
		})
	}
	for v := range seen {
		if _, ok := t.Defaults[v]; !ok && !builtins[v] {
			return nil, fmt.Errorf("{{%s}} has no default: add it under \"defaults\"", v)
		}
		t.vars = append(t.vars, v)
	}
	sort.Strings(t.vars)
	for _, n := range []string{t.OutputNode, t.PreviewNode} {
		if n != "" {
			if _, ok := t.Workflow[n]; !ok {
				return nil, fmt.Errorf("node %q named in output_node/preview_node is not in the workflow", n)
			}
		}
	}
	return &t, nil
}

// Uses reports whether the workflow has the placeholder.
func (t *Template) Uses(v string) bool {
	i := sort.SearchStrings(t.vars, v)
	return i < len(t.vars) && t.vars[i] == v
}

// Vars lists the placeholders, sorted.
func (t *Template) Vars() []string { return append([]string(nil), t.vars...) }

// Settable reports whether a request may set v: a builtin or a default.
func (t *Template) Settable(v string) bool {
	_, ok := t.Defaults[v]
	return ok || builtins[v]
}

// Fill returns the workflow with every placeholder replaced. A string that is
// exactly one placeholder takes the value's own type (so a number stays a
// number); a placeholder inside a longer string is written as text.
func (t *Template) Fill(vals map[string]any) (map[string]any, error) {
	merged := map[string]any{}
	for k, v := range t.Defaults {
		merged[k] = v
	}
	for k, v := range vals {
		merged[k] = v
	}
	for _, v := range t.vars {
		if _, ok := merged[v]; !ok {
			return nil, fmt.Errorf("%s is required by this workflow", v)
		}
	}
	out := make(map[string]any, len(t.Workflow))
	for id, node := range t.Workflow {
		out[id] = fillValue(node, merged)
	}
	return out, nil
}

func fillValue(v any, vals map[string]any) any {
	switch x := v.(type) {
	case map[string]any:
		m := make(map[string]any, len(x))
		for k, e := range x {
			m[k] = fillValue(e, vals)
		}
		return m
	case []any:
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = fillValue(e, vals)
		}
		return l
	case string:
		if m := placeholder.FindStringSubmatch(x); m != nil && m[0] == x {
			return vals[m[1]]
		}
		return placeholder.ReplaceAllStringFunc(x, func(s string) string {
			return fmt.Sprint(vals[s[2:len(s)-2]])
		})
	}
	return v
}

func walkStrings(v any, fn func(string)) {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			walkStrings(e, fn)
		}
	case []any:
		for _, e := range x {
			walkStrings(e, fn)
		}
	case string:
		fn(x)
	}
}

// LoadDir reads every *.json template in a folder, keyed by name.
func LoadDir(dir string) (map[string]*Template, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no *.json templates in %s", dir)
	}
	out := map[string]*Template{}
	for _, f := range files {
		t, err := LoadTemplate(f)
		if err != nil {
			return nil, err
		}
		out[t.Name] = t
	}
	return out, nil
}
