// Package tweak turns a request in words ("bigger head, darker colours")
// into setting changes, using a chat model behind Argos.
//
// The model only returns numbers for the generator's settings. It never
// sees or makes images or meshes.
package tweak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Wizard815/Argos/internal/draw/space"
)

// Client calls Argos's OpenAI-compatible /v1/chat/completions.
type Client struct {
	BaseURL string // Argos, e.g. http://argos:8080 (a trailing /v1 is fine too)
	Model   string // "assistant" (or empty) follows the Argos Assistant's chat model; anything else is an Argos model name
	Key     string
	HTTP    *http.Client
}

// FollowAssistant is the Model value that borrows the Argos Assistant's chat model.
const FollowAssistant = "assistant"

// Enabled reports whether an Argos address is configured.
func (c *Client) Enabled() bool { return c != nil && c.BaseURL != "" }

// root is Argos's address without a trailing /v1.
func (c *Client) root() string {
	return strings.TrimSuffix(strings.TrimRight(c.BaseURL, "/"), "/v1")
}

func (c *Client) follows() bool {
	m := strings.TrimSpace(c.Model)
	return m == "" || strings.EqualFold(m, FollowAssistant)
}

func (c *Client) do(req *http.Request) ([]byte, int, error) {
	req.Header.Set("X-Argos-Priority", "low")
	if c.Key != "" {
		req.Header.Set("Authorization", "Bearer "+c.Key)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 90 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return raw, resp.StatusCode, nil
}

// ModelName is the Argos model a tweak goes to. When following the Assistant
// it asks Argos (GET /api/assistant/status) which chat model that is now, so
// changing it under Settings -> Assistant changes it here too.
func (c *Client) ModelName(ctx context.Context) (string, error) {
	if !c.Enabled() {
		return "", errors.New("no Argos address set (DTA_ARGOS_URL)")
	}
	if !c.follows() {
		return strings.TrimSpace(c.Model), nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.root()+"/api/assistant/status", nil)
	if err != nil {
		return "", err
	}
	raw, code, err := c.do(req)
	if err != nil {
		return "", fmt.Errorf("Argos isn't answering at %s: %w", c.root(), err)
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("Argos wouldn't say which model its Assistant uses (%d: %s). Check DTA_ARGOS_KEY, or set DTA_ARGOS_MODEL to a model name", code, snippet(raw))
	}
	var st struct {
		Models struct {
			Chat struct {
				Model string `json:"model"`
				Where string `json:"where"`
			} `json:"chat"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return "", fmt.Errorf("Argos sent something unexpected for the Assistant: %s", snippet(raw))
	}
	ch := st.Models.Chat
	switch {
	case ch.Model == "":
		return "", errors.New("Argos's Assistant has no chat model yet. Pick one in Argos under Settings -> Assistant")
	case ch.Where != "engine":
		return "", errors.New("Argos's Assistant model isn't one of Argos's own models, so drawtoasset can't call it. Pick an engine model for the Assistant, or set DTA_ARGOS_MODEL")
	}
	return ch.Model, nil
}

// Result is the model's answer.
type Result struct {
	Changes map[string]float64 `json:"changes"`
	Why     string             `json:"why"`
}

const system = `You adjust settings for a program that turns a drawing into a 3D model with fixed algorithms.
You never see the model. You only change numbers.
Reply with JSON only: {"changes": {"<setting>": <number>, ...}, "why": "<one short sentence>"}.
Only use setting names from the list. Keep every value inside its range. Change only what the request asks for.`

// Ask returns setting changes for a request, starting from current.
func (c *Client) Ask(ctx context.Context, request string, current map[string]float64) (*Result, error) {
	if !c.Enabled() {
		return nil, errors.New("no Argos address set (DTA_ARGOS_URL)")
	}
	request = strings.TrimSpace(request)
	if request == "" {
		return nil, errors.New("say what to change")
	}
	if len(request) > 500 {
		request = request[:500]
	}
	var b strings.Builder
	b.WriteString("Settings (name: meaning, range, current):\n")
	for _, p := range space.Params {
		cur := current[p.Name]
		fmt.Fprintf(&b, "- %s: %s %s Range %g to %g", p.Name, p.Label+".", p.Help, p.Min, p.Max)
		if len(p.Options) > 0 {
			b.WriteString(" (")
			for i, o := range p.Options {
				if i > 0 {
					b.WriteString(", ")
				}
				fmt.Fprintf(&b, "%d = %s", i, o)
			}
			b.WriteString(")")
		}
		fmt.Fprintf(&b, ". Current %g.\n", cur)
	}
	b.WriteString("\nRequest: " + request)

	model := strings.TrimSpace(c.Model)
	if c.follows() {
		model = FollowAssistant // Argos (6a8fd27 and later) swaps in the Assistant's chat model
	}
	content, err := c.chat(ctx, model, b.String())
	if err != nil && c.follows() && errors.Is(err, errUnknownModel) {
		// an older Argos without the "assistant" model: ask which model the Assistant uses
		if model, err = c.ModelName(ctx); err != nil {
			return nil, err
		}
		content, err = c.chat(ctx, model, b.String())
	}
	if err != nil {
		return nil, err
	}
	return Parse(content)
}

var errUnknownModel = errors.New("Argos doesn't know that model")

func (c *Client) chat(ctx context.Context, model, user string) (string, error) {
	body, _ := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
		"temperature":     0.2,
		"max_tokens":      400,
		"response_format": map[string]string{"type": "json_object"},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.root()+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	raw, code, err := c.do(req)
	if err != nil {
		return "", fmt.Errorf("tweak model %s isn't answering: %w", model, err)
	}
	if code == http.StatusNotFound || (code == http.StatusBadRequest && strings.Contains(strings.ToLower(string(raw)), "model")) {
		return "", fmt.Errorf("%w %s (%d: %s)", errUnknownModel, model, code, snippet(raw))
	}
	if code != http.StatusOK {
		return "", fmt.Errorf("tweak model %s answered %d: %s", model, code, snippet(raw))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", fmt.Errorf("tweak model sent something unexpected: %s", snippet(raw))
	}
	return out.Choices[0].Message.Content, nil
}

func oneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// Parse reads the model's JSON, drops unknown settings and clamps values.
func Parse(content string) (*Result, error) {
	content = strings.TrimSpace(content)
	if i := strings.Index(content, "{"); i >= 0 {
		if j := strings.LastIndex(content, "}"); j > i {
			content = content[i : j+1]
		}
	}
	var raw struct {
		Changes map[string]any `json:"changes"`
		Why     string         `json:"why"`
	}
	if err := json.Unmarshal([]byte(content), &raw); err != nil {
		return nil, fmt.Errorf("tweak model didn't send JSON: %s", snippet([]byte(content)))
	}
	res := &Result{Changes: map[string]float64{}, Why: raw.Why}
	if len(res.Why) > 300 {
		res.Why = res.Why[:300]
	}
	for name, v := range raw.Changes {
		i := space.Index(name)
		if i < 0 {
			continue
		}
		f, ok := v.(float64)
		if !ok {
			continue
		}
		res.Changes[name] = space.Params[i].Clamp(f)
	}
	if len(res.Changes) == 0 {
		return nil, errors.New("tweak model changed nothing; try saying it another way")
	}
	return res, nil
}

func snippet(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	return s
}
