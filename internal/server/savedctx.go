package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tidwall/gjson"
)

// Saved contexts: a chat's prompt cache kept under a name, to load back later
// instead of reading the whole conversation again. The cache is llama-server's
// own (POST /slots/{id}?action=save|restore into --slot-save-path); Argos
// finds the slot the conversation is in, names the file, remembers what it
// holds and, on restore, points the conversation at the slot it went back
// into, so its next turn finds it (conversation affinity would otherwise send
// it to whichever slot it used last).
//
//	GET    /api/ctx                 -> {"contexts": [...], "kept": bool}
//	POST   /api/ctx/save            {"name", "model"?, "match"?, "slot"?, "chat"?, "min_tokens"?}
//	POST   /api/ctx/restore         {"name", "if_needed"?, "match"?}
//	DELETE /api/ctx/{name}          forgets the name (the file stays)
//
// The conversation is found by match (text from its first user message), else
// by slot, else it is the one that ran last on that model (or any model).

// slotSeen is what Argos last sent to one slot of a model.
type slotSeen struct {
	key   uint64
	first string // the first user message, cut to firstKeep
	at    time.Time
}

const firstKeep = 2000

// firstUserText is a request's first user message as plain text, or the start
// of its prompt.
func firstUserText(body []byte) string {
	msgs := gjson.GetBytes(body, "messages")
	if !msgs.IsArray() {
		msgs = gjson.GetBytes(body, "input")
	}
	text := ""
	if msgs.IsArray() {
		msgs.ForEach(func(_, m gjson.Result) bool {
			if m.Get("role").String() != "user" {
				return true
			}
			c := m.Get("content")
			if c.IsArray() {
				var parts []string
				c.ForEach(func(_, p gjson.Result) bool {
					if t := p.Get("text"); t.Exists() {
						parts = append(parts, t.String())
					}
					return true
				})
				text = strings.Join(parts, "\n")
			} else {
				text = c.String()
			}
			return false
		})
	} else {
		text = gjson.GetBytes(body, "prompt").String()
	}
	if len(text) > firstKeep {
		text = text[:firstKeep]
	}
	return text
}

// noteSlot remembers which conversation a slot of a model now holds.
func (a *affinityState) noteSlot(model string, slot int, key uint64, first string) {
	if slot < 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seen == nil {
		a.seen = map[string]map[int]slotSeen{}
	}
	if a.seen[model] == nil {
		a.seen[model] = map[int]slotSeen{}
	}
	a.seen[model][slot] = slotSeen{key: key, first: first, at: time.Now()}
}

// pointAt makes slot the one a conversation goes to next.
func (a *affinityState) pointAt(model string, slot int, key uint64) {
	if key == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.slots[model] == nil {
		a.slots[model] = &affinityMap{}
	}
	a.slots[model].put(key, strconv.Itoa(slot))
}

var spaces = regexp.MustCompile(`\s+`)

func squash(s string) string {
	return strings.ToLower(strings.TrimSpace(spaces.ReplaceAllString(s, " ")))
}

// forgetSlots drops what the slots of a model held (its process is new).
func (a *affinityState) forgetSlots(model string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.seen, model)
}

// findSeen is the slot a conversation is in: among the models given, the slot
// whose first user message matches (either holds the other, ignoring case and
// spacing), the latest when several do; with no match text, the slot used
// last. ok is false when none fits.
func (a *affinityState) findSeen(models []string, match string) (model string, slot int, seen slotSeen, ok bool) {
	m := squash(match)
	if len(m) > 300 {
		m = m[:300]
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, id := range models {
		for sl, sn := range a.seen[id] {
			if m != "" {
				if !sameStart(squash(sn.first), m) {
					continue
				}
			}
			if !ok || sn.at.After(seen.at) {
				model, slot, seen, ok = id, sl, sn, true
			}
		}
	}
	return
}

// sameStart reports whether a slot's first user message f is the one match m
// names: one holds the other (a client may wrap the person's words), but a
// short one ("hi") only when equal or at the end, or it would match anything.
func sameStart(f, m string) bool {
	if f == "" || m == "" {
		return false
	}
	if f == m {
		return true
	}
	const short = 24
	if len(m) < short {
		return strings.HasSuffix(f, " "+m)
	}
	if len(f) < short {
		return strings.HasSuffix(m, " "+f)
	}
	return strings.Contains(f, m) || strings.Contains(m, f)
}

// savedContext is one name's entry.
type savedContext struct {
	Name    string    `json:"name"`
	Model   string    `json:"model"`
	File    string    `json:"file"`
	Sig     string    `json:"sig"`
	Key     string    `json:"key,omitempty"`  // the conversation, for affinity on restore
	Chat    string    `json:"chat,omitempty"` // the caller's own id for the chat, e.g. Studio's
	First   string    `json:"first,omitempty"`
	Tokens  int       `json:"tokens"`
	Bytes   int64     `json:"bytes,omitempty"`
	SavedAt time.Time `json:"saved_at"`
}

// savedContexts lives in cfg.SavedContextsFile, or in memory when that is
// empty (lost on restart). Shared across reloads like the affinity.
var savedContexts = struct {
	sync.Mutex
	mem map[string]savedContext
}{mem: map[string]savedContext{}}

func readSavedContexts(path string) map[string]savedContext {
	if path == "" {
		out := map[string]savedContext{}
		for k, v := range savedContexts.mem {
			out[k] = v
		}
		return out
	}
	out := map[string]savedContext{}
	if data, err := os.ReadFile(path); err == nil {
		var list []savedContext
		if json.Unmarshal(data, &list) == nil {
			for _, c := range list {
				out[c.Name] = c
			}
		}
	}
	return out
}

func writeSavedContexts(path string, all map[string]savedContext) error {
	if path == "" {
		savedContexts.mem = all
		return nil
	}
	list := make([]savedContext, 0, len(all))
	for _, c := range all {
		list = append(list, c)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return os.Rename(tmp, path)
}

var ctxName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

func ctxFile(name string) string { return "ctx-" + name + ".bin" }

// slotTokens is how many tokens a slot holds (GET /slots n_prompt_tokens), or
// -1 when llama-server does not say.
func slotTokens(proxy string, slot int) int {
	resp, err := slotHTTP.Get(strings.TrimRight(proxy, "/") + "/slots")
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	for _, sl := range gjson.ParseBytes(b).Array() {
		if int(sl.Get("id").Int()) == slot && sl.Get("n_prompt_tokens").Exists() {
			return int(sl.Get("n_prompt_tokens").Int())
		}
	}
	return -1
}

// holds reports whether a slot of model already holds a conversation that
// starts with match: then there is nothing to restore.
func (a *affinityState) holds(model, match string) bool {
	m := squash(match)
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, sn := range a.seen[model] {
		if sameStart(squash(sn.first), m) {
			return true
		}
	}
	return false
}

// slotActionResult posts a slot action and returns llama-server's answer.
func slotActionResult(proxy string, slot int, action, file string) (gjson.Result, error) {
	body, _ := json.Marshal(map[string]string{"filename": file})
	url := fmt.Sprintf("%s/slots/%d?action=%s", strings.TrimRight(proxy, "/"), slot, action)
	resp, err := slotHTTP.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		return gjson.Result{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		msg := gjson.GetBytes(b, "error.message").String()
		if msg == "" {
			msg = strings.TrimSpace(string(b))
			if len(msg) > 300 {
				msg = msg[:300]
			}
		}
		return gjson.Result{}, fmt.Errorf("%s: %s", resp.Status, msg)
	}
	return gjson.ParseBytes(b), nil
}

// ctxModels are the running models a saved context can use: the one asked
// for (or the variant a pin runs in its place), else every running one.
func (s *Server) ctxModels(asked string) ([]string, error) {
	running := s.RunningModels()
	if asked != "" {
		id, ok := s.cfg.RealModelName(asked)
		if !ok {
			return nil, fmt.Errorf("there is no model %q in Argos", asked)
		}
		if _, up := running[id]; !up {
			if eff := s.effectiveModelID(id); eff != id {
				if _, up := running[eff]; up {
					id = eff
				}
			}
		}
		if _, up := running[id]; !up {
			return nil, fmt.Errorf("model %s isn't loaded. Send it a message first, then try again", id)
		}
		return []string{id}, nil
	}
	ids := make([]string, 0, len(running))
	for id := range running {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *Server) slotBusy(model string, slot int) bool {
	for _, b := range s.affinity.busySlots(model) {
		if b.ID == slot {
			return true
		}
	}
	s.affinity.mu.Lock()
	defer s.affinity.mu.Unlock()
	return s.affinity.pinned[model][slot] > 0
}

func (s *Server) handleAPICtx(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(code int, v map[string]any) {
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(v)
	}
	fail := func(code int, msg string) { reply(code, map[string]any{"ok": false, "error": msg}) }
	path := s.cfg.SavedContextsFile

	switch {
	case r.Method == http.MethodGet:
		savedContexts.Lock()
		all := readSavedContexts(path)
		savedContexts.Unlock()
		running := s.RunningModels()
		type row struct {
			savedContext
			Fits   bool   `json:"fits"`
			Reason string `json:"reason,omitempty"`
		}
		list := []row{}
		for _, c := range all {
			rw := row{savedContext: c}
			mc, ok := s.cfg.Models[c.Model]
			switch {
			case !ok:
				rw.Reason = "its model is no longer in Argos"
			case cacheSignature(mc.Cmd) != c.Sig:
				rw.Reason = "its model's settings changed (model file, context, cache type, RoPE, --parallel or KV unified)"
			case !savesSlots(mc.Cmd):
				rw.Reason = "its model has no --slot-save-path now"
			default:
				rw.Fits = true
				if _, up := running[c.Model]; !up {
					rw.Reason = "its model isn't loaded"
				}
			}
			list = append(list, rw)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].SavedAt.After(list[j].SavedAt) })
		reply(http.StatusOK, map[string]any{"ok": true, "contexts": list, "kept": path != ""})

	case r.Method == http.MethodDelete:
		name := r.PathValue("name")
		savedContexts.Lock()
		defer savedContexts.Unlock()
		all := readSavedContexts(path)
		if _, ok := all[name]; !ok {
			fail(http.StatusNotFound, "no saved context named "+name)
			return
		}
		delete(all, name)
		if err := writeSavedContexts(path, all); err != nil {
			fail(http.StatusInternalServerError, err.Error())
			return
		}
		reply(http.StatusOK, map[string]any{"ok": true, "note": "forgotten; llama-server cannot delete its file, so " + ctxFile(name) + " stays in --slot-save-path until you remove it or save this name again"})

	case r.PathValue("action") == "save":
		var req struct {
			Name      string `json:"name"`
			Model     string `json:"model"`
			Match     string `json:"match"`
			Slot      *int   `json:"slot"`
			Chat      string `json:"chat"`
			MinTokens int    `json:"min_tokens"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			fail(http.StatusBadRequest, "send JSON: {\"name\": \"projectX\"}")
			return
		}
		if !ctxName.MatchString(req.Name) {
			fail(http.StatusBadRequest, "a name is 1-64 letters, digits, dots, dashes or underscores, e.g. projectX")
			return
		}
		models, err := s.ctxModels(req.Model)
		if err != nil {
			fail(http.StatusConflict, err.Error())
			return
		}
		var model string
		var slot int
		var seen slotSeen
		if req.Slot != nil && req.Match == "" {
			if len(models) != 1 {
				fail(http.StatusBadRequest, "a slot needs its model")
				return
			}
			model, slot = models[0], *req.Slot
			s.affinity.mu.Lock()
			seen = s.affinity.seen[model][slot]
			s.affinity.mu.Unlock()
		} else {
			var ok bool
			model, slot, seen, ok = s.affinity.findSeen(models, req.Match)
			if !ok {
				if req.Match != "" {
					fail(http.StatusNotFound, "no slot holds a conversation that starts like that; it may have been pushed out by other chats, or its model restarted")
				} else {
					fail(http.StatusNotFound, "no conversation has run on a model with --slot-save-path since Argos started")
				}
				return
			}
		}
		mc := s.cfg.Models[model]
		if !savesSlots(mc.Cmd) {
			fail(http.StatusConflict, "model "+model+" has no --slot-save-path, so llama-server cannot save its slots. Add --slot-save-path /app/models/slot-cache (a folder that exists in the llama.cpp container) to its command")
			return
		}
		if s.slotBusy(model, slot) {
			fail(http.StatusConflict, fmt.Sprintf("slot %d of %s is answering right now; save again when it is done", slot, model))
			return
		}
		if req.MinTokens > 0 {
			// an automatic save: only a long chat, and only when it grew
			n := slotTokens(mc.Proxy, slot)
			if n >= 0 && n < req.MinTokens {
				reply(http.StatusOK, map[string]any{"ok": true, "skipped": fmt.Sprintf("only %d tokens; saves start at %d", n, req.MinTokens)})
				return
			}
			savedContexts.Lock()
			prev, had := readSavedContexts(path)[req.Name]
			savedContexts.Unlock()
			if had && n >= 0 && prev.Tokens == n && prev.Model == model && prev.Sig == cacheSignature(mc.Cmd) {
				reply(http.StatusOK, map[string]any{"ok": true, "skipped": "unchanged since the last save"})
				return
			}
		}
		file := ctxFile(req.Name)
		res, err := slotActionResult(mc.Proxy, slot, "save", file)
		if err != nil {
			fail(http.StatusBadGateway, "llama-server did not save it: "+err.Error())
			return
		}
		c := savedContext{Name: req.Name, Model: model, File: file, Sig: cacheSignature(mc.Cmd),
			First: seen.first, Chat: strings.TrimSpace(req.Chat), Tokens: int(res.Get("n_saved").Int()), Bytes: res.Get("n_written").Int(), SavedAt: time.Now().UTC()}
		if len(c.First) > 200 {
			c.First = c.First[:200]
		}
		if seen.key != 0 {
			c.Key = strconv.FormatUint(seen.key, 10)
		}
		savedContexts.Lock()
		all := readSavedContexts(path)
		all[c.Name] = c
		err = writeSavedContexts(path, all)
		savedContexts.Unlock()
		if err != nil {
			fail(http.StatusInternalServerError, "saved by llama-server but not listed: "+err.Error())
			return
		}
		s.proxylog.Infof("saved context %s: %s slot %d, %d tokens to %s", c.Name, model, slot, c.Tokens, file)
		reply(http.StatusOK, map[string]any{"ok": true, "context": c, "slot": slot, "kept": path != ""})

	case r.PathValue("action") == "restore":
		var req struct {
			Name     string `json:"name"`
			IfNeeded bool   `json:"if_needed"`
			Match    string `json:"match"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			fail(http.StatusBadRequest, "send JSON: {\"name\": \"projectX\"}")
			return
		}
		savedContexts.Lock()
		c, ok := readSavedContexts(path)[req.Name]
		savedContexts.Unlock()
		if !ok {
			fail(http.StatusNotFound, "no saved context named "+req.Name)
			return
		}
		mc, ok := s.cfg.Models[c.Model]
		if !ok {
			fail(http.StatusConflict, "its model "+c.Model+" is no longer in Argos")
			return
		}
		if cacheSignature(mc.Cmd) != c.Sig {
			fail(http.StatusConflict, "model "+c.Model+" now runs with other cache settings (model file, context, cache type, RoPE, --parallel or KV unified); the saved cache would not fit, so it is not loaded")
			return
		}
		if _, up := s.RunningModels()[c.Model]; !up {
			// load it as the model starts, before its first request (the
			// slot cache's ready hook), unless a restart's own save waits
			key, _ := strconv.ParseUint(c.Key, 10, 64)
			slotCache.Lock()
			_, busy := slotCache.pending[c.Model]
			if !busy {
				slotCache.pending[c.Model] = []savedSlot{{slot: 0, file: c.File, sig: c.Sig, at: time.Now(), key: key, first: c.First, name: c.Name}}
				if slotCache.log == nil {
					slotCache.log = s.proxylog
				}
			}
			slotCache.Unlock()
			if busy {
				fail(http.StatusConflict, "model "+c.Model+" isn't loaded and already has a cache waiting for its start. Send it a message first, then restore")
				return
			}
			reply(http.StatusOK, map[string]any{"ok": true, "context": c, "queued": true, "note": "model " + c.Model + " isn't loaded; " + c.Name + " loads as it starts, before its first request"})
			return
		}
		if req.IfNeeded {
			match := req.Match
			if match == "" {
				match = c.First
			}
			if s.affinity.holds(c.Model, match) {
				reply(http.StatusOK, map[string]any{"ok": true, "context": c, "skipped": "a slot already holds this chat"})
				return
			}
		}
		key, _ := strconv.ParseUint(c.Key, 10, 64)
		n := parallelFromCmd(mc.Cmd)
		slot, release := 0, func() {}
		if n >= 2 {
			// the slot it used last when free, else the free one given out
			// longest ago; held while it loads so no request lands there
			slot, release = s.affinity.pickSlot(c.Model, n, key)
			if slot < 0 {
				fail(http.StatusConflict, "every slot of "+c.Model+" is answering right now; restore again in a moment")
				return
			}
		} else if s.slotBusy(c.Model, 0) {
			fail(http.StatusConflict, "model "+c.Model+" is answering right now; restore again when it is done")
			return
		}
		res, err := slotActionResult(mc.Proxy, slot, "restore", c.File)
		release()
		if err != nil {
			fail(http.StatusBadGateway, "llama-server did not load it: "+err.Error())
			return
		}
		s.affinity.pointAt(c.Model, slot, key)
		s.affinity.noteSlot(c.Model, slot, key, c.First)
		tokens := int(res.Get("n_restored").Int())
		s.proxylog.Infof("restored context %s: %s slot %d, %d tokens from %s", c.Name, c.Model, slot, tokens, c.File)
		reply(http.StatusOK, map[string]any{"ok": true, "context": c, "slot": slot, "tokens": tokens})

	default:
		fail(http.StatusNotFound, "use GET /api/ctx, POST /api/ctx/save, POST /api/ctx/restore or DELETE /api/ctx/{name}")
	}
}
