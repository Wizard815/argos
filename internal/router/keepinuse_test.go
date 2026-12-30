package router

import (
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/stretchr/testify/assert"
)

func TestPool_KeepInUse(t *testing.T) {
	p, now := newTestPool(40, map[string]float64{"dm": 30, "old": 8, "helper": 20})
	p.keep = map[string]bool{"dm": true}
	p.keepIdle = 30 * time.Minute
	p.lastUsed["dm"] = now.Add(-20 * time.Minute)
	p.lastUsed["old"] = *now // used more recently than dm, still goes first

	evict := p.EvictionFor("helper", []string{"dm", "old"})
	assert.Equal(t, []string{"dm"}, evict, "needs the kept card, so it has to wait")
	assert.Equal(t, []string{"dm"}, p.KeptFrom("helper", evict))

	p.sizes["helper"] = 8
	assert.Equal(t, []string{"old"}, p.EvictionFor("helper", []string{"dm", "old"}), "others make room first")

	p.sizes["helper"] = 20
	*now = now.Add(11 * time.Minute) // dm idle for 31 minutes
	assert.Empty(t, p.KeptFrom("helper", []string{"dm"}))

	p.OnServeStart("dm")
	*now = now.Add(2 * time.Hour)
	assert.Equal(t, []string{"dm"}, p.KeptFrom("helper", []string{"dm"}), "a long answer is in use")
}

func TestPool_KeptModelsMayUnloadEachOther(t *testing.T) {
	p, now := newTestPool(40, map[string]float64{"dm": 30, "other-dm": 30})
	p.keep = map[string]bool{"dm": true, "other-dm": true}
	p.keepIdle = 30 * time.Minute
	p.lastUsed["dm"] = *now

	assert.Empty(t, p.KeptFrom("other-dm", []string{"dm"}))
}

func TestPool_KeptUseSurvivesAReload(t *testing.T) {
	pc := config.PoolConfig{KeepInUse: config.KeepInUseConfig{Models: []string{"reload-dm"}}}
	p, now := newTestPool(40, map[string]float64{"reload-dm": 30})
	p.initKeep(pc)
	p.OnServeDone("reload-dm")

	next, nextNow := newTestPool(40, map[string]float64{"reload-dm": 30})
	next.initKeep(pc)
	*nextNow = now.Add(time.Minute)
	assert.Equal(t, []string{"reload-dm"}, next.KeptFrom("x", []string{"reload-dm"}))
}

func TestPool_NightOnly(t *testing.T) {
	p, now := newTestPool(40, nil)
	p.night = config.NightOnlyConfig{Models: []string{"trainer"}, Apps: []string{"Overseer"}, From: "23:00", To: "07:00"}

	*now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	assert.NotEmpty(t, p.NightHold("trainer", "ip:1.2.3.4", false))
	assert.NotEmpty(t, p.NightHold("embed", "key:overseer", true))
	assert.NotEmpty(t, p.NightHold("embed", "ip:1.2.3.4|overseer", true))
	assert.Empty(t, p.NightHold("embed", "key:overseer", false), "a lookup someone waits for")
	assert.Empty(t, p.NightHold("embed", "key:faith", true))

	*now = time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	assert.Empty(t, p.NightHold("trainer", "key:overseer", true))
	*now = time.Date(2026, 1, 1, 6, 59, 0, 0, time.UTC)
	assert.Empty(t, p.NightHold("trainer", "", false))

	p.night.Timezone = "America/Detroit" // 06:59 UTC is 01:59 there
	assert.Empty(t, p.NightHold("trainer", "", false))
	*now = time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC) // 18:30 there
	assert.NotEmpty(t, p.NightHold("trainer", "", false))
}
