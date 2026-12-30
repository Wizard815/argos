package scheduler

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/swaputil"
	"github.com/stretchr/testify/assert"
)

// keepPlanner: "helper" needs "dm" unloaded, and dm is kept while inUse.
type keepPlanner struct {
	stubPlanner
	inUse bool
	hours string
}

func (k *keepPlanner) KeptFrom(target, _ string, evict []string) []string {
	if k.inUse && target != "dm" {
		return evict
	}
	return nil
}
func (k *keepPlanner) HoursHold(string, string, bool) string { return k.hours }
func (k *keepPlanner) MaxWait() time.Duration                { return time.Second }
func (k *keepPlanner) StaysLoaded(string) (bool, float64)    { return false, 0 }

func keepFIFO(k *keepPlanner) (*FIFO, *fakeEffects) {
	eff := newFakeEffects()
	eff.states["dm"] = process.StateReady
	eff.states["helper"] = process.StateStopped
	k.evict = map[string][]string{"helper": {"dm"}}
	return newFIFO(k, eff), eff
}

func keepReq(model, id string) HandlerReq {
	r := req(model)
	r.Ctx = WithRequestID(context.Background(), id)
	r.Arrived = time.Now().Add(-time.Hour) // past any wait limit
	return r
}

func TestFIFO_KeptModelIsNotUnloaded(t *testing.T) {
	k := &keepPlanner{inUse: true}
	s, eff := keepFIFO(k)

	s.OnRequest(keepReq("helper", "keep-1"))
	s.OnTick()
	assert.Empty(t, eff.starts, "waits however long it has waited")

	s.OnRequest(keepReq("dm", "keep-2"))
	assert.Equal(t, 1, eff.served("dm"), "the kept model is not queued behind the waiter")

	k.inUse = false
	s.OnServeDone(ServeDoneEvent{ModelID: "dm"})
	assert.Len(t, eff.starts, 1)
}

func TestFIFO_KeptModelGoesOnlyOnAPersonsGoNext(t *testing.T) {
	k := &keepPlanner{inUse: true}
	s, eff := keepFIFO(k)
	defer Marks.Forget("keep-3")

	Marks.Urge("keep-3") // an app asking for high priority
	s.OnRequest(keepReq("helper", "keep-3"))
	s.OnTick()
	assert.Empty(t, eff.starts)

	Marks.Force("keep-3")
	s.OnTick()
	assert.Len(t, eff.starts, 1)
}

func TestFIFO_HoursHoldWaitsEvenWithRoom(t *testing.T) {
	k := &keepPlanner{hours: "waits for its hours"}
	s, eff := keepFIFO(k)
	k.evict = nil

	s.OnRequest(keepReq("helper", "keep-4"))
	assert.Empty(t, eff.starts)
	k.hours = ""
	s.OnTick()
	assert.Len(t, eff.starts, 1)
}

func TestFIFO_OnlySoManyRequestsWaitForARule(t *testing.T) {
	k := &keepPlanner{inUse: true}
	s, eff := keepFIFO(k)
	for i := range maxRuleWaits {
		s.OnRequest(keepReq("helper", fmt.Sprintf("cap-%d", i)))
	}
	assert.Empty(t, eff.grants)

	s.OnRequest(keepReq("helper", "cap-over"))
	if assert.Len(t, eff.grants, 1) {
		var full swaputil.ConcurrencyLimitError
		assert.ErrorAs(t, eff.grants[0].err, &full)
		assert.Contains(t, full.Message, "schedule rule")
	}

	s.OnRequest(keepReq("dm", "cap-dm"))
	assert.Equal(t, 1, eff.served("dm"), "the kept model still answers")
}

type givingUp struct{ *keepPlanner }

func (givingUp) GiveUp() time.Duration { return time.Minute }

func TestFIFO_AutoHoldTurnsAwayALongWait(t *testing.T) {
	k := &keepPlanner{inUse: true}
	eff := newFakeEffects()
	eff.states["dm"] = process.StateReady
	eff.states["helper"] = process.StateStopped
	k.evict = map[string][]string{"helper": {"dm"}}
	s := newFIFO(givingUp{k}, eff)

	fresh := keepReq("helper", "give-1")
	fresh.Arrived = time.Now()
	s.OnRequest(fresh)
	s.OnRequest(keepReq("helper", "give-2")) // has waited an hour
	s.OnTick()
	if assert.Len(t, eff.grants, 1) {
		var busy swaputil.ConcurrencyLimitError
		assert.ErrorAs(t, eff.grants[0].err, &busy)
		assert.Contains(t, busy.Message, "busy, try later")
	}
	assert.Empty(t, eff.starts)
}
