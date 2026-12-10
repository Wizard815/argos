package modelscan

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// NodesKey lists, on a model the scan made from another machine's files,
// the GPU nodes that have its file. The pool runs such a model there by
// default, since this machine does not have the file.
const NodesKey = "argos_nodes"

// NodeFile is a model file on a GPU node, its path relative to the node's
// models folder.
type NodeFile struct {
	Node string
	Path string
}

// ScanNodes makes models for the .gguf files GPU nodes have and this machine
// does not: same ids and command as Scan would give them (the path under
// the first of opts.Dirs, which the node resolves by file name), marked as
// base models and with the nodes that have them. local is the ids Scan found
// here; a file both sides have is one model, the one Scan made.
func ScanNodes(opts Options, local []string, files []NodeFile) ([]byte, []string, error) {
	if strings.TrimSpace(opts.CmdTemplate) == "" {
		return nil, nil, fmt.Errorf("modelscan: CmdTemplate must not be empty")
	}
	root := "/models"
	if len(opts.Dirs) > 0 {
		if abs, err := filepath.Abs(opts.Dirs[0]); err == nil {
			root = abs
		}
	}
	here := make(map[string]bool, len(local))
	for _, id := range local {
		here[id] = true
	}
	type entry struct {
		path  string
		nodes []string
	}
	found := map[string]*entry{}
	for _, f := range files {
		rel := path.Clean(strings.TrimPrefix(filepath.ToSlash(f.Path), "/"))
		if strings.HasPrefix(rel, "..") || !strings.EqualFold(path.Ext(rel), ".gguf") {
			continue
		}
		base := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
		if IsHelperFile(rel, base) || isNonFirstShard(base) {
			continue
		}
		id := opts.NamePrefix + sanitizeName(base)
		if here[id] {
			continue
		}
		e := found[id]
		if e == nil {
			e = &entry{path: filepath.Join(root, filepath.FromSlash(rel))}
			found[id] = e
		}
		if !containsString(e.nodes, f.Node) {
			e.nodes = append(e.nodes, f.Node)
		}
	}
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	models := make(map[string]generatedModel, len(ids))
	for _, id := range ids {
		e := found[id]
		sort.Strings(e.nodes)
		models[id] = generatedModel{
			Cmd:      strings.ReplaceAll(opts.CmdTemplate, "${MODEL_PATH}", e.path),
			Env:      opts.Env,
			TTL:      opts.TTL,
			Metadata: map[string]any{BaseModelKey: true, NodesKey: e.nodes},
		}
	}
	var buf bytes.Buffer
	buf.WriteString("# Generated from the model files on GPU nodes (argos-node) that this machine\n" +
		"# does not have. Do not hand-edit: it is rewritten when a node's files change.\n")
	if len(models) == 0 {
		buf.WriteString("models: {}\n")
		return buf.Bytes(), ids, nil
	}
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(generatedFile{Models: models}); err != nil {
		return nil, nil, fmt.Errorf("modelscan: encoding yaml: %w", err)
	}
	enc.Close()
	return buf.Bytes(), ids, nil
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
