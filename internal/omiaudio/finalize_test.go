package omiaudio

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// After "finalize" the client's pings are still answered while the last
// utterance is transcribed, and the stream still ends with a normal close.
func TestOmiAudio_PingAnsweredAfterFinalize(t *testing.T) {
	release := make(chan struct{})
	stt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseMultipartForm(1 << 20)
		<-release
		json.NewEncoder(w).Encode(map[string]any{"text": "hello", "segments": []map[string]any{{"text": "hello", "start": 0, "end": 1}}})
	}))
	defer stt.Close()
	srv := httptest.NewServer(newTestService(stt.URL))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(srv.URL, "http")+"/v3/stream?sample_rate=16000", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	c.Read(ctx) // ready
	var pcm []byte
	for _, f := range concat(tone(0.3, 0), tone(1, 0.3), tone(1.5, 0)) {
		v := int16(math.Round(float64(f) * 32000))
		pcm = append(pcm, byte(v), byte(v>>8))
	}
	c.Write(ctx, websocket.MessageBinary, pcm)
	c.Write(ctx, websocket.MessageText, []byte("finalize"))
	time.Sleep(200 * time.Millisecond)
	type got struct {
		msgs  int
		close websocket.StatusCode
	}
	end := make(chan got, 1)
	go func() {
		for n := 0; ; n++ {
			if _, _, err := c.Read(ctx); err != nil {
				end <- got{n, websocket.CloseStatus(err)}
				return
			}
		}
	}()
	pctx, pcancel := context.WithTimeout(ctx, 3*time.Second)
	defer pcancel()
	if err := c.Ping(pctx); err != nil {
		t.Fatalf("ping after finalize: %v", err)
	}
	close(release)
	if g := <-end; g.msgs != 1 || g.close != websocket.StatusNormalClosure {
		t.Fatalf("got %+v", g)
	}
}
