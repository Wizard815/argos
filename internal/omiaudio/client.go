package omiaudio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Wizard815/Argos/internal/config"
)

// segment is one transcribed stretch, times in seconds from the clip's start.
type segment struct {
	Text  string  `json:"text"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// client makes the model calls, through Argos's own API.
type client struct {
	http *http.Client
	// plainJSON is set once the STT model refuses verbose_json; from then on
	// every utterance is one segment, which the VAD already bounds.
	plainJSON atomic.Bool
}

func newClient() *client {
	return &client{http: &http.Client{Timeout: 5 * time.Minute}}
}

func (c *client) do(ctx context.Context, cfg config.OmiAudioConfig, method, path, ctype string, body []byte) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, cfg.URL+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", ctype)
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	if cfg.App != "" {
		req.Header.Set("X-Argos-App", cfg.App)
	}
	return c.http.Do(req)
}

func multipartAudio(fields map[string]string, wav []byte) (string, []byte, error) {
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return "", nil, err
		}
	}
	fw, err := w.CreateFormFile("file", "audio.wav")
	if err != nil {
		return "", nil, err
	}
	if _, err := fw.Write(wav); err != nil {
		return "", nil, err
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return w.FormDataContentType(), b.Bytes(), nil
}

func readErr(resp *http.Response) error {
	msg, _ := io.ReadAll(io.LimitReader(resp.Body, 400))
	return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(msg)))
}

// transcribe sends one clip of 16 kHz audio to the STT model.
func (c *client) transcribe(ctx context.Context, cfg config.OmiAudioConfig, audio []float32) ([]segment, error) {
	if len(audio) < SampleRate/10 {
		return nil, nil
	}
	wav := wavBytes(audio)
	fields := map[string]string{"model": cfg.STTModel}
	if l := cfg.Language; l != "" && l != "auto" && l != "multi" {
		fields["language"] = l
	}
	var body struct {
		Text     string    `json:"text"`
		Segments []segment `json:"segments"`
	}
	for _, format := range []string{"verbose_json", "json"} {
		if format == "verbose_json" && c.plainJSON.Load() {
			continue
		}
		fields["response_format"] = format
		ctype, payload, err := multipartAudio(fields, wav)
		if err != nil {
			return nil, err
		}
		resp, err := c.do(ctx, cfg, http.MethodPost, "/v1/audio/transcriptions", ctype, payload)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusBadRequest && format == "verbose_json" {
			resp.Body.Close()
			c.plainJSON.Store(true)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			err := readErr(resp)
			resp.Body.Close()
			return nil, err
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("STT answer is not JSON: %w", err)
		}
		break
	}
	var out []segment
	for _, s := range body.Segments {
		if t := strings.TrimSpace(s.Text); t != "" {
			out = append(out, segment{Text: t, Start: round3(s.Start), End: round3(s.End)})
		}
	}
	if len(out) == 0 {
		if t := strings.TrimSpace(body.Text); t != "" {
			out = append(out, segment{Text: t, Start: 0, End: round3(float64(len(audio)) / SampleRate)})
		}
	}
	return out, nil
}

// embed returns the speaker embedding of an audio file (any format the
// embedding model reads), or nil when no embedding model is set.
func (c *client) embed(ctx context.Context, cfg config.OmiAudioConfig, audioFile []byte) ([]float64, error) {
	if cfg.EmbedModel == "" {
		return nil, nil
	}
	ctype, payload, err := multipartAudio(nil, audioFile)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, cfg, http.MethodPost, "/upstream/"+url.PathEscape(cfg.EmbedModel)+"/embed", ctype, payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, readErr(resp)
	}
	var body struct {
		Embedding []float64 `json:"embedding"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("embedding answer is not JSON: %w", err)
	}
	if len(body.Embedding) == 0 {
		return nil, fmt.Errorf("embedding model returned no embedding")
	}
	return body.Embedding, nil
}

// speak turns text into audio with the TTS model; it returns the audio and its content type.
func (c *client) speak(ctx context.Context, cfg config.OmiAudioConfig, text string) ([]byte, string, error) {
	payload, _ := json.Marshal(map[string]string{
		"model": cfg.TTSModel, "input": text, "voice": cfg.TTSVoice, "response_format": "mp3",
	})
	resp, err := c.do(ctx, cfg, http.MethodPost, "/v1/audio/speech", "application/json", payload)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", readErr(resp)
	}
	audio, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, "", err
	}
	ctype := resp.Header.Get("Content-Type")
	if ctype == "" {
		ctype = "audio/mpeg"
	}
	return audio, ctype, nil
}

func round3(f float64) float64 { return float64(int64(f*1000+0.5*sign(f))) / 1000 }

func sign(f float64) float64 {
	if f < 0 {
		return -1
	}
	return 1
}
