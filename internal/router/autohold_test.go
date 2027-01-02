package router

import (
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/stretchr/testify/assert"
)

func autoHoldPool(sizes map[string]float64) (*poolSwapper, *time.Time) {
	p, now := newTestPool(40, sizes)
	p.initAutoHold(config.Config{Models: map[string]config.ModelConfig{
		"chat": {Cmd: "llama-server --slot-save-path /s"}, "embed": {Cmd: "llama-server"},
	}}, config.AutoHoldConfig{Enabled: true, HotRequests: 3, HotMinutes: 10})
	p.initRules(config.PoolConfig{})
	return p, now
}

func TestPool_AutoHoldKeepsABusyModel(t *testing.T) {
	p, now := autoHoldPool(map[string]float64{"chat": 30, "other": 30})
	for range 2 {
		p.OnClientStart("chat", "", false)
		p.OnClientDone("chat", "")
	}
	p.OnClientStart("chat", "", true) // low priority does not count
	p.OnClientDone("chat", "")
	assert.Empty(t, p.KeptFrom("other", "", []string{"chat"}))

	p.OnClientStart("chat", "", false)
	p.OnClientDone("chat", "")
	assert.Equal(t, []string{"chat"}, p.KeptFrom("other", "", []string{"chat"}))

	*now = now.Add(11 * time.Minute)
	assert.Empty(t, p.KeptFrom("other", "", []string{"chat"}), "quiet again")
}

func TestPool_AutoHoldQuietModel(t *testing.T) {
	p, now := autoHoldPool(map[string]float64{"chat": 8, "embed": 1, "big": 45})
	p.OnServeStart("chat")
	p.OnServeDone("chat")
	*now = now.Add(30 * time.Second)
	stays, _ := p.StaysLoaded("chat")
	assert.True(t, stays, "a chat's next turn may be coming")
	*now = now.Add(31 * time.Second)
	stays, _ = p.StaysLoaded("chat")
	assert.False(t, stays)

	assert.Equal(t, 90*time.Second, p.quiet("big"), "slow to load, so it stays longer")
	assert.True(t, p.savesOnSwap("chat"))
	assert.False(t, p.savesOnSwap("embed"), "no --slot-save-path")
}
