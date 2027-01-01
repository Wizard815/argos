package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router"
	"github.com/Wizard815/Argos/internal/swaputil"
)

// The failover selector uses its first target that works. A target whose PC
// does not answer, or that just failed, goes to the back of the line; a
// request that fails on one target is sent to the next.

// failoverCooldown is how long a target that failed is tried last. A PC that
// stops answering and returns is used again at once.
const failoverCooldown = time.Minute

type failoverTracker struct {
	mu     sync.Mutex
	failed map[string]time.Time // model id -> when it last failed
	now    func() time.Time
}

func newFailoverTracker() *failoverTracker {
	return &failoverTracker{failed: map[string]time.Time{}, now: time.Now}
}

func (f *failoverTracker) fail(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed[id] = f.now()
}

func (f *failoverTracker) ok(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.failed, id)
}

func (f *failoverTracker) cooling(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, found := f.failed[id]
	return found && f.now().Sub(t) < failoverCooldown
}

func (s *Server) modelID(target string) string {
	if id, ok := s.cfg.RealModelName(target); ok {
		return id
	}
	return target
}

// failoverOrder is targets with the usable ones first, each part in the
// configured order.
func (s *Server) failoverOrder(f *failoverTracker, targets []string) []string {
	reach, _ := s.local.(router.ReachGuard)
	usable := make([]string, 0, len(targets))
	var rest []string
	for _, t := range targets {
		id := s.modelID(t)
		switch {
		case reach != nil && reach.UnreachableWhy(id) != "":
			f.ok(id) // when its PC is back, use it at once
			rest = append(rest, t)
		case f.cooling(id):
			rest = append(rest, t)
		default:
			usable = append(usable, t)
		}
	}
	return append(usable, rest...)
}

// cancelNoteKey holds the *atomic.Bool that says Argos itself stopped the
// request (Cancel in Schedule -> Live, the loop guard).
type cancelNoteKey struct{}

// noteCancel marks a request stopped by Argos, so serveFailover does not hand
// it to the next target.
func noteCancel(ctx context.Context, cancel context.CancelCauseFunc) context.CancelCauseFunc {
	note, _ := ctx.Value(cancelNoteKey{}).(*atomic.Bool)
	if note == nil {
		return cancel
	}
	return func(cause error) {
		note.Store(true)
		cancel(cause)
	}
}

// serveFailover sends r (which names targets[0]) down the chain, and on to the
// next target while one fails before answering.
func (s *Server) serveFailover(f *failoverTracker, next http.Handler, w http.ResponseWriter, r *http.Request, selectorID string, targets []string) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			swaputil.SendResponse(w, r, http.StatusBadRequest, "could not read request body")
			return
		}
	}

	stopped := &atomic.Bool{}
	r = r.WithContext(context.WithValue(r.Context(), cancelNoteKey{}, stopped))
	for i, target := range targets {
		req := r.Clone(r.Context())
		req.Body = io.NopCloser(bytes.NewReader(body))
		if i > 0 {
			var err error
			if req, err = swaputil.ReplaceRequestModel(req, targets[0], target); err != nil {
				swaputil.SendResponse(w, r, http.StatusBadRequest, err.Error())
				return
			}
		}
		id := s.modelID(target)
		last := i == len(targets)-1
		fw := &failoverWriter{w: w, header: http.Header{}}
		// 502: the model's server did not answer. 500 with the model not
		// ready: it did not start. A 500 from a loaded model is its answer.
		fw.failed = func(code int) bool {
			return !stopped.Load() && (code == http.StatusBadGateway ||
				(code == http.StatusInternalServerError && s.local.RunningModels()[id] != process.StateReady))
		}
		fw.hold = !last
		next.ServeHTTP(fw, withSelectorContext(req, selectorID))

		if r.Context().Err() != nil {
			return // the client left: nothing to learn or to retry
		}
		if stopped.Load() {
			return // Argos stopped it: no other target gets it either
		}
		if !fw.didFail {
			f.ok(id)
			return
		}
		f.fail(id)
		if last {
			return
		}
		s.proxylog.Warnf("selector: id=%s target=%s failed with %d, trying %s", selectorID, target, fw.status, targets[i+1])
	}
}

// failoverWriter passes a response through, except a failed one while another
// target is left: that one is dropped.
type failoverWriter struct {
	w       http.ResponseWriter
	header  http.Header
	failed  func(int) bool
	hold    bool
	status  int
	didFail bool
}

func (f *failoverWriter) committed() bool { return f.status != 0 && !(f.didFail && f.hold) }

func (f *failoverWriter) Header() http.Header {
	if f.committed() {
		return f.w.Header()
	}
	return f.header
}

func (f *failoverWriter) WriteHeader(code int) {
	if f.status != 0 {
		return
	}
	if code < http.StatusOK {
		f.w.WriteHeader(code)
		return
	}
	f.status = code
	f.didFail = f.failed(code)
	if f.didFail && f.hold {
		return
	}
	for k, v := range f.header {
		f.w.Header()[k] = v
	}
	f.w.WriteHeader(code)
}

func (f *failoverWriter) Write(p []byte) (int, error) {
	if f.status == 0 {
		f.WriteHeader(http.StatusOK)
	}
	if !f.committed() {
		return len(p), nil
	}
	return f.w.Write(p)
}

func (f *failoverWriter) Flush() {
	if fl, ok := f.w.(http.Flusher); ok && f.committed() {
		fl.Flush()
	}
}

// WroteHeader and MarkStatus implement swaputil.StatusMarker.
func (f *failoverWriter) WroteHeader() bool { return f.status != 0 }

func (f *failoverWriter) MarkStatus(code int) {
	f.status = code
	if m, ok := f.w.(swaputil.StatusMarker); ok {
		m.MarkStatus(code)
	}
}
