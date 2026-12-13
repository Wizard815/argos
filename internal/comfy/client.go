package comfy

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"
)

// Client talks to one ComfyUI server.
type Client struct {
	Base string // e.g. http://comfyui:8188
	HTTP *http.Client
	// Poll is how often a job's history is read while it runs.
	Poll time.Duration
}

// NewClient returns a client for base.
func NewClient(base string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), HTTP: &http.Client{Timeout: 2 * time.Minute}, Poll: 500 * time.Millisecond}
}

// File is one saved output.
type File struct {
	Node      string
	Filename  string
	Subfolder string
	Type      string // output or temp
}

// Ext is the file's lower-case extension without the dot.
func (f File) Ext() string { return strings.TrimPrefix(strings.ToLower(path.Ext(f.Filename)), ".") }

var imageExts = map[string]string{"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp", "gif": "image/gif"}
var meshExts = map[string]string{"glb": "model/gltf-binary", "gltf": "model/gltf+json", "obj": "model/obj", "fbx": "application/octet-stream", "stl": "model/stl", "ply": "application/octet-stream", "usdz": "model/vnd.usdz+zip"}

// MimeType of a saved file, or "" when it is neither an image nor a mesh.
func MimeType(ext string) string {
	if m, ok := imageExts[ext]; ok {
		return m
	}
	return meshExts[ext]
}

// JobError is a failure ComfyUI reported for the job (a bad input, a missing
// model file, an exception in a node). It is the caller's or the workflow's
// problem, not a broken connection.
type JobError struct{ Msg string }

func (e *JobError) Error() string { return e.Msg }

func (c *Client) do(ctx context.Context, method, p string, body io.Reader, ctype string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Base+p, body)
	if err != nil {
		return nil, err
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	return c.HTTP.Do(req)
}

func (c *Client) postJSON(ctx context.Context, p string, v any, out any) (int, error) {
	b, _ := json.Marshal(v)
	resp, err := c.do(ctx, http.MethodPost, p, bytes.NewReader(b), "application/json")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if out != nil && len(data) > 0 {
		_ = json.Unmarshal(data, out)
	}
	return resp.StatusCode, nil
}

// Health reports whether ComfyUI answers.
func (c *Client) Health(ctx context.Context) error {
	resp, err := c.do(ctx, http.MethodGet, "/system_stats", nil, "")
	if err != nil {
		return fmt.Errorf("ComfyUI at %s isn't answering: %w", c.Base, err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("ComfyUI at %s answered %d to /system_stats", c.Base, resp.StatusCode)
	}
	return nil
}

// Upload puts an input image into ComfyUI's input folder under a fresh name
// and returns the name for a LoadImage node.
func (c *Client) Upload(ctx context.Context, data []byte) (string, error) {
	name := "argos-" + randHex(8) + ".png"
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("image", name)
	fw.Write(data)
	mw.WriteField("type", "input")
	mw.WriteField("overwrite", "true")
	mw.Close()
	resp, err := c.do(ctx, http.MethodPost, "/upload/image", &buf, mw.FormDataContentType())
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		Name      string `json:"name"`
		Subfolder string `json:"subfolder"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK || json.Unmarshal(b, &out) != nil || out.Name == "" {
		return "", fmt.Errorf("ComfyUI refused the image upload (%d): %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if out.Subfolder != "" {
		return out.Subfolder + "/" + out.Name, nil
	}
	return out.Name, nil
}

// Queue sends a filled workflow and returns its prompt id.
func (c *Client) Queue(ctx context.Context, workflow map[string]any) (string, error) {
	var out struct {
		PromptID   string          `json:"prompt_id"`
		Error      json.RawMessage `json:"error"`
		NodeErrors json.RawMessage `json:"node_errors"`
	}
	code, err := c.postJSON(ctx, "/prompt", map[string]any{"prompt": workflow, "client_id": "argos-comfy"}, &out)
	if err != nil {
		return "", fmt.Errorf("ComfyUI at %s isn't answering: %w", c.Base, err)
	}
	if code != http.StatusOK || out.PromptID == "" {
		return "", &JobError{Msg: "ComfyUI refused the workflow: " + promptError(out.Error, out.NodeErrors)}
	}
	return out.PromptID, nil
}

// promptError makes ComfyUI's validation answer readable: the top message and
// each node's errors ("Value not in list: ckpt_name ...") in one line.
func promptError(top, nodes json.RawMessage) string {
	var parts []string
	var e struct {
		Message string `json:"message"`
		Details string `json:"details"`
	}
	if json.Unmarshal(top, &e) == nil && e.Message != "" {
		parts = append(parts, strings.TrimSpace(e.Message+" "+e.Details))
	} else if s := strings.Trim(string(top), `"`); s != "" && s != "null" {
		parts = append(parts, s)
	}
	var ne map[string]struct {
		ClassType string `json:"class_type"`
		Errors    []struct {
			Message string `json:"message"`
			Details string `json:"details"`
		} `json:"errors"`
	}
	if json.Unmarshal(nodes, &ne) == nil {
		ids := make([]string, 0, len(ne))
		for id := range ne {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			for _, er := range ne[id].Errors {
				parts = append(parts, fmt.Sprintf("node %s (%s): %s", id, ne[id].ClassType, strings.TrimSpace(er.Message+": "+er.Details)))
			}
		}
	}
	if len(parts) == 0 {
		return "no reason given"
	}
	return strings.Join(parts, "; ")
}

type historyEntry struct {
	Status struct {
		StatusStr string  `json:"status_str"`
		Completed bool    `json:"completed"`
		Messages  [][]any `json:"messages"`
	} `json:"status"`
	Outputs map[string]map[string]json.RawMessage `json:"outputs"`
}

// Wait polls the job until it is done and returns its saved files. When ctx
// ends first (the caller hung up or the timeout passed) the job is cancelled
// so the GPU does not keep working for nobody.
func (c *Client) Wait(ctx context.Context, id string) ([]File, error) {
	t := time.NewTicker(c.Poll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			cctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			c.Cancel(cctx, id)
			cancel()
			return nil, ctx.Err()
		case <-t.C:
		}
		resp, err := c.do(ctx, http.MethodGet, "/history/"+url.PathEscape(id), nil, "")
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			return nil, fmt.Errorf("ComfyUI at %s stopped answering: %w", c.Base, err)
		}
		var h map[string]historyEntry
		err = json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&h)
		resp.Body.Close()
		if err != nil {
			continue
		}
		e, ok := h[id]
		if !ok {
			continue // still queued or running
		}
		if e.Status.StatusStr == "error" {
			return nil, &JobError{Msg: "ComfyUI failed the job: " + execError(e.Status.Messages)}
		}
		return collectFiles(e.Outputs), nil
	}
}

// execError pulls the node and exception out of ComfyUI's status messages.
func execError(msgs [][]any) string {
	for _, m := range msgs {
		if len(m) != 2 || m[0] != "execution_error" {
			continue
		}
		d, _ := m[1].(map[string]any)
		return strings.TrimSpace(fmt.Sprintf("node %v (%v): %v", d["node_id"], d["node_type"], d["exception_message"]))
	}
	return "no reason given (see ComfyUI's log)"
}

// collectFiles lists every saved file in a job's outputs: images, gifs, "3d"
// (Save 3D Model) and any custom node's list of {filename, subfolder, type}.
func collectFiles(outputs map[string]map[string]json.RawMessage) []File {
	var files []File
	nodes := make([]string, 0, len(outputs))
	for id := range outputs {
		nodes = append(nodes, id)
	}
	sort.Strings(nodes)
	for _, id := range nodes {
		keys := make([]string, 0, len(outputs[id]))
		for k := range outputs[id] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			var list []map[string]any
			if json.Unmarshal(outputs[id][k], &list) != nil {
				continue
			}
			for _, item := range list {
				name, _ := item["filename"].(string)
				if name == "" {
					continue
				}
				sub, _ := item["subfolder"].(string)
				typ, _ := item["type"].(string)
				files = append(files, File{Node: id, Filename: name, Subfolder: sub, Type: typ})
			}
		}
	}
	return files
}

// Fetch downloads one saved file.
func (c *Client) Fetch(ctx context.Context, f File) ([]byte, error) {
	q := url.Values{"filename": {f.Filename}, "subfolder": {f.Subfolder}, "type": {f.Type}}
	resp, err := c.do(ctx, http.MethodGet, "/view?"+q.Encode(), nil, "")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("ComfyUI answered %d for %s", resp.StatusCode, f.Filename)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 512<<20))
}

// Cancel stops a queued or running job. Newer ComfyUI has /api/jobs/{id}/cancel;
// older ones get a queue delete and an interrupt for that prompt only.
func (c *Client) Cancel(ctx context.Context, id string) {
	code, err := c.postJSON(ctx, "/api/jobs/"+url.PathEscape(id)+"/cancel", map[string]any{}, nil)
	if err == nil && code == http.StatusOK {
		return
	}
	c.postJSON(ctx, "/queue", map[string]any{"delete": []string{id}}, nil)
	c.postJSON(ctx, "/interrupt", map[string]any{"prompt_id": id}, nil)
}

// Free asks ComfyUI to unload its models and give the VRAM back.
func (c *Client) Free(ctx context.Context) error {
	code, err := c.postJSON(ctx, "/free", map[string]any{"unload_models": true, "free_memory": true}, nil)
	if err != nil {
		return fmt.Errorf("ComfyUI at %s isn't answering: %w", c.Base, err)
	}
	if code != http.StatusOK {
		return fmt.Errorf("ComfyUI answered %d to /free", code)
	}
	return nil
}

// NodeTypes returns the node classes this ComfyUI has (built in and custom).
func (c *Client) NodeTypes(ctx context.Context) (map[string]bool, error) {
	resp, err := c.do(ctx, http.MethodGet, "/object_info", nil, "")
	if err != nil {
		return nil, fmt.Errorf("ComfyUI at %s isn't answering: %w", c.Base, err)
	}
	defer resp.Body.Close()
	var info map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return nil, fmt.Errorf("reading /object_info: %w", err)
	}
	out := make(map[string]bool, len(info))
	for k := range info {
		out[k] = true
	}
	return out, nil
}

// Missing lists the node classes a template needs that ComfyUI does not have.
func (t *Template) Missing(have map[string]bool) []string {
	set := map[string]bool{}
	for _, n := range t.Workflow {
		if ct, _ := n["class_type"].(string); ct != "" && !have[ct] {
			set[ct] = true
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// IsJobError reports whether err is ComfyUI refusing or failing the job.
func IsJobError(err error) bool {
	var je *JobError
	return errors.As(err, &je)
}

// ObjectInfo is ComfyUI's /object_info: every node class and its inputs.
type ObjectInfo map[string]struct {
	Input struct {
		Required map[string][]json.RawMessage `json:"required"`
		Optional map[string][]json.RawMessage `json:"optional"`
	} `json:"input"`
}

// ObjectInfo reads every node class and its inputs.
func (c *Client) ObjectInfo(ctx context.Context) (ObjectInfo, error) {
	resp, err := c.do(ctx, http.MethodGet, "/object_info", nil, "")
	if err != nil {
		return nil, fmt.Errorf("ComfyUI at %s isn't answering: %w", c.Base, err)
	}
	defer resp.Body.Close()
	var info ObjectInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&info); err != nil {
		return nil, fmt.Errorf("reading /object_info: %w", err)
	}
	return info, nil
}

// comboOptions reads a combo input's choices: the old form is a list as the
// first element, the newer one is "COMBO" with {"options": [...]}.
func comboOptions(spec []json.RawMessage) []string {
	if len(spec) == 0 {
		return nil
	}
	var list []string
	if json.Unmarshal(spec[0], &list) == nil {
		return list
	}
	var typ string
	if json.Unmarshal(spec[0], &typ) == nil && typ == "COMBO" && len(spec) > 1 {
		var o struct {
			Options []string `json:"options"`
		}
		if json.Unmarshal(spec[1], &o) == nil {
			return o.Options
		}
	}
	return nil
}

// Choices returns, for each placeholder that fills a combo input (checkpoint,
// LoRA, sampler, texture size ...), the values this ComfyUI offers, so a form
// can show a list instead of a text box.
func (t *Template) Choices(info ObjectInfo) map[string][]string {
	out := map[string][]string{}
	for _, node := range t.Workflow {
		ct, _ := node["class_type"].(string)
		ni, ok := info[ct]
		if !ok {
			continue
		}
		inputs, _ := node["inputs"].(map[string]any)
		for k, v := range inputs {
			s, ok := v.(string)
			if !ok {
				continue
			}
			m := placeholder.FindStringSubmatch(s)
			if m == nil || m[0] != s {
				continue
			}
			spec := ni.Input.Required[k]
			if spec == nil {
				spec = ni.Input.Optional[k]
			}
			if opts := comboOptions(spec); len(opts) > 0 {
				out[m[1]] = opts
			}
		}
	}
	return out
}
