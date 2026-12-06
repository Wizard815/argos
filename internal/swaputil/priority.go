package swaputil

import (
	"net/http"
	"strings"
)

// How much a request may push other work aside, as its caller asks.
//
// An app that knows its request can wait (a nightly summary, an embedding
// batch) says low: the scheduler then never unloads a model to serve it. It is
// served at once by a model that is already loaded and has room, and otherwise
// waits until loading its model would unload nothing. An app that knows a
// person is waiting says high: it may unload a model that is only staying
// loaded because it was used a moment ago (the same as Go next on Schedule ->
// Live). Neither changes the order of requests for the same model.
//
// The builder in front of the engine drops high unless the caller's API key
// has the scheduler control rule, so any app may lower itself but only a
// trusted one may push in.
const (
	PriorityLow  = "low"
	PriorityHigh = "high"
)

// PriorityHeader is the header a caller asks for a priority in.
const PriorityHeader = "X-Argos-Priority"

// PriorityOf reads a request's priority: low, high, or "" for the usual
// handling. A request that declares no priority but an intent of batch (bulk
// work nobody is waiting on) is low. Anything unknown is "".
func PriorityOf(r *http.Request) string {
	if r == nil {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(r.Header.Get(PriorityHeader))) {
	case PriorityLow:
		return PriorityLow
	case PriorityHigh:
		return PriorityHigh
	case "", "normal":
		if IntentOf(r) == IntentBatch {
			return PriorityLow
		}
	}
	return ""
}
