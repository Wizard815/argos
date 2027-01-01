package omiaudio

import (
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/Wizard815/Argos/internal/config"
)

type nopLog struct{}

func (nopLog) Infof(string, ...any) {}
func (nopLog) Warnf(string, ...any) {}

// tone is f Hz at amplitude amp for secs seconds; silence is amp 0.
func tone(secs, amp float64) []float32 {
	out := make([]float32, int(secs*SampleRate))
	for i := range out {
		out[i] = float32(amp * math.Sin(2*math.Pi*220*float64(i)/SampleRate))
	}
	return out
}

func concat(parts ...[]float32) []float32 {
	var out []float32
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func TestOmiAudio_WAVRoundTrip(t *testing.T) {
	in := tone(0.5, 0.5)
	got, rate, err := parseWAV(wavBytes(in))
	if err != nil || rate != SampleRate || len(got) != len(in) {
		t.Fatalf("parseWAV: err=%v rate=%d len=%d want %d", err, rate, len(got), len(in))
	}
	for i := range in {
		if math.Abs(float64(got[i]-in[i])) > 1.0/16000 {
			t.Fatalf("sample %d: got %v want %v", i, got[i], in[i])
		}
	}
	if _, _, err := parseWAV([]byte("not audio at all")); err == nil {
		t.Fatal("parseWAV accepted a non-WAV")
	}
}

func TestOmiAudio_ResampleLength(t *testing.T) {
	if n := len(resampleLinear(make([]float32, 48000), 48000, 16000)); n != 16000 {
		t.Fatalf("48k->16k: %d samples", n)
	}
}

func TestOmiAudio_VADFindsUtterances(t *testing.T) {
	audio := concat(tone(0.5, 0), tone(1.5, 0.3), tone(1.5, 0), tone(1.0, 0.3), tone(1.5, 0))
	v := newEnergyVAD(1000, 12)
	var spans []span
	for i := 0; i < len(audio); i += 640 { // 40 ms frames, as Omi relays them
		spans = append(spans, v.feed(audio[i:min(i+640, len(audio))])...)
	}
	if sp, ok := v.flush(); ok {
		spans = append(spans, sp)
	}
	if len(spans) != 2 {
		t.Fatalf("want 2 utterances, got %d: %v", len(spans), spans)
	}
	if a := float64(spans[0].a) / SampleRate; math.Abs(a-0.5) > 0.05 {
		t.Fatalf("first utterance starts at %.2fs, want ~0.5s", a)
	}
	if a := float64(spans[1].a) / SampleRate; math.Abs(a-3.5) > 0.05 {
		t.Fatalf("second utterance starts at %.2fs, want ~3.5s", a)
	}
}

func TestOmiAudio_VADCutsLongSpeech(t *testing.T) {
	v := newEnergyVAD(1000, 2)
	spans := v.feed(tone(5, 0.3))
	if len(spans) < 2 {
		t.Fatalf("5 s of speech with a 2 s cap gave %d spans", len(spans))
	}
}

func TestOmiAudio_SessionAudioDiscard(t *testing.T) {
	s := &sessionAudio{}
	s.append(tone(1, 0.1))
	s.discardBefore(8000)
	if s.start != 8000 || s.end() != 16000 || len(s.slice(0, 20000)) != 8000 {
		t.Fatalf("start=%d end=%d", s.start, s.end())
	}
}

func TestOmiAudio_SpeakerTracker(t *testing.T) {
	tr := &speakerTracker{match: 0.75}
	a, b := []float64{1, 0, 0}, []float64{0, 1, 0}
	if tr.assign(a) != 0 || tr.assign(b) != 1 || tr.assign([]float64{0.9, 0.1, 0}) != 0 || tr.assign(nil) != 0 {
		t.Fatal("speaker assignment is wrong")
	}
}

// fakeArgos answers the three model calls the service makes.
func fakeArgos(t *testing.T, sttCalls *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" || r.Header.Get("X-Argos-App") != "omi" {
			http.Error(w, "bad auth", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			sttCalls.Add(1)
			if r.FormValue("model") != "stt" || r.FormValue("response_format") != "verbose_json" {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			f, _, _ := r.FormFile("file")
			data, _ := io.ReadAll(f)
			samples, _, _ := parseWAV(data)
			secs := float64(len(samples)) / SampleRate
			_ = json.NewEncoder(w).Encode(map[string]any{"text": "hello", "segments": []map[string]any{{"text": " hello ", "start": 0, "end": secs}}})
		case "/upstream/emb/embed":
			_ = json.NewEncoder(w).Encode(map[string]any{"embedding": []float64{1, 0, 0}})
		case "/v1/audio/speech":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write([]byte("MP3"))
		default:
			http.NotFound(w, r)
		}
	}))
}

func newTestService(url string) *Service {
	return New(config.OmiAudioConfig{URL: url, APIKey: "k", STTModel: "stt", EmbedModel: "emb"}, nopLog{})
}

func upload(t *testing.T, h http.Handler, path string, wav []byte) map[string]any {
	ctype, body, _ := multipartAudio(map[string]string{"diarize": "true"}, wav)
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", ctype)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func TestOmiAudio_TranscribeAndEmbed(t *testing.T) {
	var calls atomic.Int32
	argos := fakeArgos(t, &calls)
	defer argos.Close()
	svc := newTestService(argos.URL)
	wav := wavBytes(concat(tone(0.5, 0), tone(1.5, 0.3), tone(1.5, 0), tone(1.0, 0.3), tone(1.5, 0)))

	out := upload(t, svc, "/v2/transcribe", wav)
	segs := out["segments"].([]any)
	if out["text"] != "hello hello" || len(segs) != 2 || calls.Load() != 2 {
		t.Fatalf("got %v (calls %d)", out, calls.Load())
	}
	first := segs[0].(map[string]any)
	if first["speaker"] != "SPEAKER_00" || math.Abs(first["start"].(float64)-0.5) > 0.05 {
		t.Fatalf("first segment %v", first)
	}

	emb := upload(t, svc, "/v2/embedding", wav)
	if len(emb["embedding"].([]any)) != 3 {
		t.Fatalf("embedding %v", emb)
	}
}

func TestOmiAudio_TTS(t *testing.T) {
	var calls atomic.Int32
	argos := fakeArgos(t, &calls)
	defer argos.Close()
	rec := httptest.NewRecorder()
	newTestService(argos.URL).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/tts", strings.NewReader(`{"text":"hi"}`)))
	if rec.Code != http.StatusOK || rec.Body.String() != "MP3" || rec.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("tts: %d %q %q", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
}

func TestOmiAudio_StreamSendsReadyThenSegments(t *testing.T) {
	var calls atomic.Int32
	argos := fakeArgos(t, &calls)
	defer argos.Close()
	srv := httptest.NewServer(newTestService(argos.URL))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v3/stream?sample_rate=16000", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseNow()
	_, msg, err := conn.Read(ctx)
	if err != nil || !strings.Contains(string(msg), `"ready"`) {
		t.Fatalf("first message %q err %v", msg, err)
	}
	wav := wavBytes(concat(tone(0.5, 0), tone(1.5, 0.3), tone(1.5, 0), tone(1.0, 0.3)))
	pcm := wav[44:]
	for i := 0; i < len(pcm); i += 1280 {
		if err := conn.Write(ctx, websocket.MessageBinary, pcm[i:min(i+1280, len(pcm))]); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Write(ctx, websocket.MessageText, []byte("finalize")); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	for {
		_, msg, err := conn.Read(ctx)
		if err != nil {
			if websocket.CloseStatus(err) != websocket.StatusNormalClosure {
				t.Fatalf("stream ended with %v", err)
			}
			break
		}
		var m map[string]any
		_ = json.Unmarshal(msg, &m)
		got = append(got, m)
	}
	if len(got) != 2 {
		t.Fatalf("want 2 segments (one flushed by finalize), got %v", got)
	}
	for _, k := range []string{"text", "start", "end", "speaker", "is_user", "person_id", "type"} {
		if _, ok := got[0][k]; !ok {
			t.Fatalf("segment lacks %q: %v", k, got[0])
		}
	}
	if math.Abs(got[1]["start"].(float64)-3.5) > 0.05 {
		t.Fatalf("second segment start %v", got[1]["start"])
	}
}

func TestOmiAudio_FfmpegReadsOnlyAudioFiles(t *testing.T) {
	args := strings.Join(ffmpegArgs("/tmp/x"), " ")
	for _, want := range []string{"-format_whitelist " + ffmpegInputFormats, "-protocol_whitelist file", "-i /tmp/x"} {
		if !strings.Contains(args, want) {
			t.Fatalf("ffmpeg args %q lack %q", args, want)
		}
	}
	if strings.Index(args, "-protocol_whitelist") > strings.Index(args, "-i ") {
		t.Fatal("the whitelists must come before the input")
	}
	for _, bad := range []string{"hls", "concat", "pipe:0"} {
		if strings.Contains(strings.Split(args, " pipe:1")[0], bad) {
			t.Fatalf("ffmpeg args %q allow %q", args, bad)
		}
	}
}
