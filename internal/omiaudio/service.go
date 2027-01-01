// Package omiaudio serves the wire protocol the Omi backend uses for its
// self-hosted audio (the protocol of Omi's omi-audio service), so Omi needs
// no audio container of its own: transcription, speech and speaker
// embeddings are ordinary Argos models, called through Argos's API.
//
//	WS   /v3/stream?sample_rate=16000  PCM16 mono frames in, "finalize" ends;
//	                                   {"type":"ready"} first, then one JSON
//	                                   segment per utterance
//	POST /v1/transcribe                multipart file -> {"text","segments"}
//	POST /v2/transcribe                same, with speaker labels (diarize=true)
//	POST /v2/embedding                 multipart file -> {"embedding":[...]}
//	POST /v1/tts                       {"text"} -> audio/mpeg
//	GET  /health                       {"status":"healthy","ready":true}
package omiaudio

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/Wizard815/Argos/internal/config"
)

const (
	embedMinSamples = SampleRate * 6 / 10 // shorter clips give no reliable voice embedding
	maxUploadBytes  = 512 << 20
)

// Logger is the part of Argos's log monitor this package uses.
type Logger interface {
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
}

// Service is the Omi audio listener's handler. Its settings change on reload.
type Service struct {
	cfg    atomic.Pointer[config.OmiAudioConfig]
	client *client
	log    Logger
	mux    *http.ServeMux
}

// New returns a Service using cfg (defaults filled in).
func New(cfg config.OmiAudioConfig, log Logger) *Service {
	s := &Service{client: newClient(), log: log}
	s.Update(cfg)
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("GET /health", s.health)
	s.mux.HandleFunc("GET /v3/stream", s.stream)
	s.mux.HandleFunc("POST /v1/transcribe", s.transcribeV1)
	s.mux.HandleFunc("POST /v2/transcribe", s.transcribeV2)
	s.mux.HandleFunc("POST /v2/embedding", s.embedding)
	s.mux.HandleFunc("POST /v1/tts", s.tts)
	return s
}

// Update swaps in new settings (a config reload); streams already open keep theirs.
func (s *Service) Update(cfg config.OmiAudioConfig) {
	c := cfg.OmiAudioDefaults()
	s.cfg.Store(&c)
}

func (s *Service) settings() config.OmiAudioConfig { return *s.cfg.Load() }

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) health(w http.ResponseWriter, _ *http.Request) {
	c := s.settings()
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "healthy", "ready": true, "asr_engine": "argos", "asr_url": c.URL,
		"asr_model": c.STTModel, "tts_model": c.TTSModel, "tts_voice": c.TTSVoice,
		"embed_model": c.EmbedModel, "diarize": c.EmbedModel != "",
	})
}

// embedAudio is the speaker embedding of a 16 kHz clip, or nil (too short, no model, or an error).
func (s *Service) embedAudio(ctx context.Context, c config.OmiAudioConfig, audio []float32) []float64 {
	if c.EmbedModel == "" || len(audio) < embedMinSamples {
		return nil
	}
	emb, err := s.client.embed(ctx, c, wavBytes(audio))
	if err != nil {
		s.log.Warnf("omi audio: speaker embedding failed: %v", err)
		return nil
	}
	return emb
}

func detectedLanguage(c config.OmiAudioConfig) string {
	if c.Language == "auto" || c.Language == "multi" {
		return "en"
	}
	return c.Language
}

// readUpload returns the bytes of the multipart "file" field.
func readUpload(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	f, _, err := r.FormFile("file")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func (s *Service) transcribeV1(w http.ResponseWriter, r *http.Request) { s.transcribeFile(w, r, false) }

func (s *Service) transcribeV2(w http.ResponseWriter, r *http.Request) {
	diarize := true
	if v := r.FormValue("diarize"); v != "" {
		diarize = strings.EqualFold(v, "true")
	}
	s.transcribeFile(w, r, diarize)
}

func (s *Service) transcribeFile(w http.ResponseWriter, r *http.Request, diarize bool) {
	data, err := readUpload(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "multipart field \"file\" is missing: " + err.Error()})
		return
	}
	c := s.settings()
	audio, err := decodeAudio(r.Context(), data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	segs, err := s.transcribeAll(r.Context(), c, audio, diarize)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "speech-to-text failed: " + err.Error()})
		return
	}
	texts := make([]string, 0, len(segs))
	for _, sg := range segs {
		texts = append(texts, sg["text"].(string))
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": strings.TrimSpace(strings.Join(texts, " ")), "segments": segs})
}

// transcribeAll cuts a whole file into utterances with the VAD, as the live
// stream does, and transcribes each one.
func (s *Service) transcribeAll(ctx context.Context, c config.OmiAudioConfig, audio []float32, diarize bool) ([]map[string]any, error) {
	segs := []map[string]any{}
	if len(audio) == 0 {
		return segs, nil
	}
	vad := newEnergyVAD(c.MinSilenceMs, c.MaxUtteranceSeconds)
	var spans []span
	const step = SampleRate * 30
	for i := 0; i < len(audio); i += step {
		spans = append(spans, vad.feed(audio[i:min(i+step, len(audio))])...)
	}
	if sp, ok := vad.flush(); ok {
		spans = append(spans, sp)
	}
	if len(spans) == 0 {
		spans = []span{{0, len(audio)}}
	}
	tracker := &speakerTracker{match: c.SpeakerMatch}
	failures := 0
	var lastErr error
	for _, sp := range spans {
		clip := audio[max(0, sp.a):min(sp.b, len(audio))]
		if len(clip) < minSpeechSample {
			continue
		}
		parts, err := s.client.transcribe(ctx, c, clip)
		if err != nil {
			failures++
			lastErr = err
			s.log.Warnf("omi audio: transcribing %.1f-%.1fs failed: %v", float64(sp.a)/SampleRate, float64(sp.b)/SampleRate, err)
			continue
		}
		for _, p := range parts {
			label := "SPEAKER_00"
			if diarize {
				a := min(max(int(p.Start*SampleRate), 0), len(clip))
				b := min(max(int(p.End*SampleRate), a), len(clip))
				label = speakerLabel(tracker.assign(s.embedAudio(ctx, c, clip[a:b])))
			}
			off := float64(sp.a) / SampleRate
			segs = append(segs, map[string]any{
				"text": p.Text, "start": round3(off + p.Start), "end": round3(off + p.End),
				"speaker": label, "detected_language": detectedLanguage(c),
			})
		}
	}
	if failures > 0 && len(segs) == 0 {
		return nil, lastErr
	}
	return segs, nil
}

func (s *Service) embedding(w http.ResponseWriter, r *http.Request) {
	c := s.settings()
	if c.EmbedModel == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "embedding unavailable (omiAudio.embedModel is not set)"})
		return
	}
	data, err := readUpload(w, r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "multipart field \"file\" is missing: " + err.Error()})
		return
	}
	// The file goes to the embedding model as sent: it reads and resamples it
	// the way omi-audio did, so stored voice profiles keep matching.
	emb, err := s.client.embed(r.Context(), c, data)
	if err != nil {
		s.log.Warnf("omi audio: /v2/embedding failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not embed: " + err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"embedding": emb})
}

func (s *Service) tts(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be JSON {\"text\": ...}"})
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "empty text"})
		return
	}
	audio, ctype, err := s.client.speak(r.Context(), s.settings(), text)
	if err != nil {
		s.log.Warnf("omi audio: TTS failed: %v", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "tts engine unavailable: " + err.Error()})
		return
	}
	w.Header().Set("Content-Type", ctype)
	_, _ = w.Write(audio)
}

type utterance struct {
	a, b  int
	audio []float32
}

// stream is the live transcription WebSocket. Reading and transcribing are
// separate goroutines: a slow model call (a model starting cold) must not
// stop this side reading, or the backend's keepalive pings go unanswered and
// it drops the stream.
func (s *Service) stream(w http.ResponseWriter, r *http.Request) {
	rate := SampleRate
	if v := r.URL.Query().Get("sample_rate"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			rate = n
		}
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	conn.SetReadLimit(8 << 20)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	c := s.settings()

	send := func(v any) error {
		b, _ := json.Marshal(v)
		wctx, wcancel := context.WithTimeout(ctx, 30*time.Second)
		defer wcancel()
		return conn.Write(wctx, websocket.MessageText, b)
	}
	if err := send(map[string]string{"type": "ready"}); err != nil {
		conn.CloseNow()
		return
	}

	pending := make(chan utterance, 1024)
	var sendFailed atomic.Bool
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // the worker: transcribes utterances in order and sends them
		defer wg.Done()
		tracker := &speakerTracker{match: c.SpeakerMatch}
		for u := range pending {
			if sendFailed.Load() {
				continue
			}
			t0 := time.Now()
			parts, err := s.client.transcribe(ctx, c, u.audio)
			if err != nil {
				s.log.Warnf("omi audio: stream utterance %.1f-%.1fs failed: %v", float64(u.a)/SampleRate, float64(u.b)/SampleRate, err)
				continue
			}
			if len(parts) == 0 {
				continue
			}
			texts := make([]string, len(parts))
			for i, p := range parts {
				texts[i] = p.Text
			}
			spk := 0
			if c.EmbedModel != "" {
				spk = tracker.assign(s.embedAudio(ctx, c, u.audio))
			}
			text := strings.Join(texts, " ")
			err = send(map[string]any{
				"text": text, "start": round3(float64(u.a) / SampleRate), "end": round3(float64(u.b) / SampleRate),
				"speaker": speakerLabel(spk),
				// required by Omi's TranscriptSegment (no default); this side never knows them
				"is_user": false, "person_id": nil, "type": "utterance",
			})
			if err != nil {
				sendFailed.Store(true)
				cancel()
				continue
			}
			s.log.Infof("omi audio: stream %.1f-%.1fs -> %q in %.1fs", float64(u.a)/SampleRate, float64(u.b)/SampleRate,
				truncate(text, 40), time.Since(t0).Seconds())
		}
	}()

	audio := &sessionAudio{}
	vad := newEnergyVAD(c.MinSilenceMs, c.MaxUtteranceSeconds)
	emittedUntil := 0
	queue := func(sp span) {
		a := max(sp.a, emittedUntil)
		if sp.b-a < minSpeechSample {
			return
		}
		select {
		case pending <- utterance{a, sp.b, audio.slice(a, sp.b)}:
		default:
			s.log.Warnf("omi audio: stream queue full, dropping %.1f-%.1fs", float64(a)/SampleRate, float64(sp.b)/SampleRate)
		}
		emittedUntil = max(emittedUntil, sp.b)
	}

	finalized := false
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			break
		}
		if typ == websocket.MessageText {
			if strings.TrimSpace(string(data)) == "finalize" {
				if sp, ok := vad.flush(); ok {
					queue(sp)
				}
				finalized = true
				break
			}
			continue
		}
		chunk := pcm16ToFloat(data)
		if rate != SampleRate {
			chunk = resampleLinear(chunk, rate, SampleRate)
		}
		audio.append(chunk)
		for _, sp := range vad.feed(chunk) {
			queue(sp)
		}
		audio.discardBefore(vad.retainFrom())
	}
	close(pending)
	if !finalized {
		cancel() // the client is gone: nothing left to send to
	}
	if finalized {
		// keep reading: that is what answers the client's pings while the last
		// utterances are transcribed, and notices when it hangs up
		go func() {
			for {
				if _, _, err := conn.Read(ctx); err != nil {
					cancel()
					return
				}
			}
		}()
	}
	wg.Wait() // after finalize, every queued utterance is sent before the close
	if finalized && !sendFailed.Load() {
		_ = conn.Close(websocket.StatusNormalClosure, "")
		return
	}
	conn.CloseNow()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "..."
}
