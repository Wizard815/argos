package router

import (
	"io"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/process"
	"github.com/Wizard815/Argos/internal/router/scheduler"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func busySwapper(t *testing.T, guard config.BusyGuardConfig) (*poolSwapper, *time.Time) {
	t.Helper()
	outsideSwapper(t) // resets the outside VRAM carried over reloads
	conf := config.Config{Models: map[string]config.ModelConfig{"a": {VRAM: 10}, "b": {VRAM: 10}, "big": {VRAM: 40}}}
	conf.Routing.Router.Settings.Pool = config.PoolConfig{Cards: []float64{32, 32}, ReserveGiB: 2, ProtectSeconds: 60, Placement: "auto", BusyGuard: guard}
	p := newPoolSwapper(conf, logmon.NewWriter(io.Discard), nil)
	now := time.Unix(100000, 0)
	p.now = func() time.Time { return now }
	return p, &now
}

// readBusy feeds n readings 5 s apart.
func readBusy(p *poolSwapper, now *time.Time, n int, live map[string]float64, running map[string]process.ProcessState) {
	for range n {
		p.sampleBusy(live, running)
		*now = now.Add(outsideEvery)
	}
}

func TestPool_BusyGuardSkipsACardOtherWorkKeepsBusy(t *testing.T) {
	p, now := busySwapper(t, config.BusyGuardConfig{})
	ok, cards := p.fits("a", nil)
	require.True(t, ok)
	assert.Equal(t, []string{"0"}, cards, "both idle: the first card")

	// another app: 200 MB of VRAM, card 0 at 100%
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 2}, nil)
	ok, cards = p.fits("a", nil)
	require.True(t, ok)
	assert.Equal(t, []string{"1"}, cards, "card 0 is busy with other work")

	// even with a model already on card 1, the quiet card still wins
	p.placed["b"] = []string{"1"}
	ok, cards = p.fits("a", []string{"b"})
	require.True(t, ok)
	assert.Equal(t, []string{"1"}, cards)

	st := p.status(map[string]process.ProcessState{"b": process.StateReady}, scheduler.Status{})
	assert.Equal(t, 50.0, st.BusyGuardPct)
	require.NotNil(t, st.Cards[0].OtherBusyPct)
	assert.Equal(t, 100.0, *st.Cards[0].OtherBusyPct)
	assert.True(t, st.Cards[0].Busy)
	assert.False(t, st.Cards[1].Busy)
}

func TestPool_BusyGuardStillUsesABusyCardWhenNothingElseFits(t *testing.T) {
	p, now := busySwapper(t, config.BusyGuardConfig{})
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 0}, nil)
	p.placed["b"] = []string{"1"}
	p.sizes["b"] = 30 // card 1 is full
	ok, cards := p.fits("a", []string{"b"})
	require.True(t, ok)
	assert.Equal(t, []string{"0"}, cards, "slow beats not at all")
}

func TestPool_BusyGuardNeedsItToLast(t *testing.T) {
	p, now := busySwapper(t, config.BusyGuardConfig{})
	readBusy(p, now, busySamples-1, map[string]float64{"0": 100, "1": 0}, nil)
	readBusy(p, now, 1, map[string]float64{"0": 5, "1": 0}, nil)
	_, cards := p.fits("a", nil)
	assert.Equal(t, []string{"0"}, cards, "a spike: the lowest recent reading is 5%")

	// readings stop coming: an old reading does not keep a card busy
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 0}, nil)
	_, cards = p.fits("a", nil)
	assert.Equal(t, []string{"1"}, cards)
	*now = now.Add(busyStale + time.Second)
	_, cards = p.fits("a", nil)
	assert.Equal(t, []string{"0"}, cards)
}

func TestPool_BusyGuardIgnoresArgosOwnWork(t *testing.T) {
	p, now := busySwapper(t, config.BusyGuardConfig{})
	p.placed["b"] = []string{"0"}
	running := map[string]process.ProcessState{"b": process.StateReady}

	// b is answering on card 0: its 100% is Argos's own
	p.busy["b"] = 1
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 0}, running)
	assert.Equal(t, 0.0, p.otherBusy(p.cards[0]))

	// just finished: the card is still winding down
	delete(p.busy, "b")
	p.lastUsed["b"] = *now
	readBusy(p, now, 1, map[string]float64{"0": 100, "1": 0}, running)
	assert.Empty(t, p.busyHist["0"])

	// loading counts as Argos's too
	p.lastUsed["b"] = now.Add(-time.Hour)
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 0}, map[string]process.ProcessState{"b": process.StateStarting})
	assert.Empty(t, p.busyHist["0"])

	// b idle and ready, card still 100%: something else is on it
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 0}, running)
	assert.Equal(t, 100.0, p.otherBusy(p.cards[0]))
}

func TestPool_BusyGuardThresholdAndOff(t *testing.T) {
	p, now := busySwapper(t, config.BusyGuardConfig{MinBusyPercent: 90})
	readBusy(p, now, busySamples, map[string]float64{"0": 80, "1": 0}, nil)
	_, cards := p.fits("a", nil)
	assert.Equal(t, []string{"0"}, cards, "80% is under the 90% set")

	off := false
	p, now = busySwapper(t, config.BusyGuardConfig{Enabled: &off})
	readBusy(p, now, busySamples, map[string]float64{"0": 100, "1": 0}, nil)
	_, cards = p.fits("a", nil)
	assert.Equal(t, []string{"0"}, cards, "guard off")
	assert.Zero(t, p.status(nil, scheduler.Status{}).BusyGuardPct)
}

func TestPool_BusyGuardSplitPutsTheBusyCardLast(t *testing.T) {
	conf := config.Config{Models: map[string]config.ModelConfig{"big": {VRAM: 40}}}
	conf.Routing.Router.Settings.Pool = config.PoolConfig{Cards: []float64{32, 16, 32}, ReserveGiB: 0, ProtectSeconds: 60, Placement: "auto"}
	p := newPoolSwapper(conf, logmon.NewWriter(io.Discard), nil)
	now := time.Unix(100000, 0)
	p.now = func() time.Time { return now }
	_, cards := p.fits("big", nil)
	assert.Equal(t, []string{"0", "2"}, cards, "the two biggest")
	readBusy(p, &now, busySamples, map[string]float64{"0": 100, "1": 0, "2": 0}, nil)
	_, cards = p.fits("big", nil)
	assert.Equal(t, []string{"1", "2"}, cards, "16+32 holds it without the busy card")
}

func TestPool_BusyGuardSlowsAMachineInAutoPlacement(t *testing.T) {
	opts := []autoOption{{machine: "local", ids: []string{"0"}}, {machine: "pc2", ids: []string{"pc2:0"}}}
	assert.Equal(t, "local", bestOption("m", opts).machine, "a full tie: the list order")
	opts[0].hot = 100
	assert.Equal(t, "pc2", bestOption("m", opts).machine)
}

func TestPool_BusyGuardReadsTheEnginesOwnReadingFirst(t *testing.T) {
	SetCardBusySource(func() map[string]float64 { return map[string]float64{"0": 42} })
	t.Cleanup(func() { SetCardBusySource(nil) })
	assert.Equal(t, map[string]float64{"0": 42}, cardBusy())
}
