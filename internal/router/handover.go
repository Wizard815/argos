package router

import (
	"fmt"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/process"
)

// handoverReq carries a reload's process hand-over into the run loop, which owns
// the process table: detaching and adopting both mutate that table, so they
// cannot be done from the reload goroutine.
type handoverReq struct {
	// detach names models to remove from the table without stopping them.
	detach []string
	// adopt registers already-running processes, replacing same-ID instances
	// this router created but never served traffic with.
	adopt map[string]process.Process
	// detached receives the processes removed by detach. Always non-nil: the
	// caller uses it to wait for the run loop to apply the request.
	detached chan<- map[string]process.Process
}

// DetachRunning removes models from the process table without stopping them and
// returns the live processes so a replacement router can adopt them. A hot
// reload uses it to carry over children whose configuration did not change.
func (b *baseRouter) DetachRunning(models []string) map[string]process.Process {
	if len(models) == 0 {
		return map[string]process.Process{}
	}
	respond := make(chan map[string]process.Process, 1)
	select {
	case b.handoverCh <- handoverReq{detach: models, detached: respond}:
	case <-b.runDone:
		return map[string]process.Process{}
	}
	select {
	case detached := <-respond:
		return detached
	case <-b.runDone:
		return map[string]process.Process{}
	}
}

// Adopt registers processes that are already running so this router serves them
// in place of the instances it created for the same IDs. Call it before the
// router serves traffic.
func (b *baseRouter) Adopt(models map[string]process.Process) {
	if len(models) == 0 {
		return
	}
	respond := make(chan map[string]process.Process, 1)
	select {
	case b.handoverCh <- handoverReq{adopt: models, detached: respond}:
	case <-b.runDone:
		return
	}
	select {
	case <-respond:
	case <-b.runDone:
	}
}

// stopReplaced stops an instance this router created but never served traffic
// with, so adopting a live process for the same ID does not leak its goroutine.
func stopReplaced(existing, adopted process.Process) {
	if existing == nil || existing == adopted {
		return
	}
	_ = existing.Stop(5 * time.Second)
	retire(existing)
}

// retire ends a stopped process's own goroutine. Its router cannot do that by
// cancelling the context they share when it handed a live process over.
func retire(p process.Process) {
	if r, ok := p.(interface{ Retire() }); ok {
		r.Retire()
	}
}

func (b *baseRouter) handedOver(id string) bool {
	b.procMu.RLock()
	defer b.procMu.RUnlock()
	return b.handed[id]
}

// handedOverErr is what a request for a handed-over model gets. The wording is
// the shutdown answer's, which main sends again to the next server.
func (b *baseRouter) handedOverErr() error { return fmt.Errorf("%s is shutting down", b.name) }

// serving counts the requests each process is answering. It is shared by every
// router: a model carried over a reload in the middle of an answer is not idle
// for the router that adopts it, though that one never granted the request.
var serving = servingCount{n: map[process.Process]int{}}

type servingCount struct {
	mu sync.Mutex
	n  map[process.Process]int
}

func (c *servingCount) add(p process.Process, d int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[p] += d; c.n[p] <= 0 {
		delete(c.n, p)
	}
}

// Serving implements scheduler.ServingReporter.
func (b *baseRouter) Serving(id string) bool {
	p, ok := b.proc(id)
	if !ok {
		return false
	}
	serving.mu.Lock()
	defer serving.mu.Unlock()
	return serving.n[p] > 0
}
