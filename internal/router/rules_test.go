package router

import (
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/stretchr/testify/assert"
)

func rulePool(sizes map[string]float64, rules ...config.ScheduleRule) (*poolSwapper, *time.Time) {
	ruleUses.Lock()
	ruleUses.m = map[string]ruleUse{}
	ruleUses.Unlock()
	p, now := newTestPool(40, sizes)
	p.initRules(config.PoolConfig{Rules: rules})
	return p, now
}

func TestPool_RuleKeepsAModel(t *testing.T) {
	p, now := rulePool(map[string]float64{"big": 30, "old": 8, "helper": 20},
		config.ScheduleRule{Models: []string{"big"}, KeepMinutes: 30})
	p.OnClientStart("big", "ip:1", false)
	p.OnClientDone("big", "ip:1")
	*now = now.Add(20 * time.Minute)
	p.lastUsed["old"] = *now // used more recently than big, still goes first

	evict := p.EvictionFor("helper", []string{"big", "old"})
	assert.Equal(t, []string{"big"}, evict, "needs the kept card, so it has to wait")
	assert.Equal(t, []string{"big"}, p.KeptFrom("helper", "ip:2", evict))
	assert.False(t, p.savesOnSwap("big"))

	p.sizes["helper"] = 8
	assert.Equal(t, []string{"old"}, p.EvictionFor("helper", []string{"big", "old"}), "others make room first")

	*now = now.Add(11 * time.Minute)
	assert.Empty(t, p.KeptFrom("helper", "ip:2", []string{"big"}))

	p.OnClientStart("big", "ip:1", false)
	*now = now.Add(2 * time.Hour)
	assert.Equal(t, []string{"big"}, p.KeptFrom("helper", "ip:2", []string{"big"}), "a long answer is in use")
}

func TestPool_RuleByApp(t *testing.T) {
	p, _ := rulePool(map[string]float64{"a": 30, "b": 30},
		config.ScheduleRule{Apps: []string{"Studio"}, KeepMinutes: 10, SaveContext: true})
	p.OnClientStart("a", "key:other", false)
	p.OnClientDone("a", "key:other")
	assert.Empty(t, p.KeptFrom("b", "key:other", []string{"a"}), "no matching app used it")

	p.OnClientStart("a", "ip:1|studio", false)
	p.OnClientDone("a", "ip:1|studio")
	assert.Equal(t, []string{"a"}, p.KeptFrom("b", "key:other", []string{"a"}))
	assert.Empty(t, p.KeptFrom("b", "key:studio", []string{"a"}), "the app's own requests are not held")
	assert.True(t, p.savesOnSwap("a"))
}

func TestPool_RuleUseSurvivesAReload(t *testing.T) {
	rule := config.ScheduleRule{Models: []string{"a"}, KeepMinutes: 30}
	p, now := rulePool(map[string]float64{"a": 30}, rule)
	p.OnClientStart("a", "", false)
	p.OnClientDone("a", "")

	next, nextNow := newTestPool(40, map[string]float64{"a": 30})
	next.initRules(config.PoolConfig{Rules: []config.ScheduleRule{rule}})
	*nextNow = now.Add(time.Minute)
	assert.Equal(t, []string{"a"}, next.KeptFrom("x", "", []string{"a"}))
}

func TestPool_RuleHours(t *testing.T) {
	p, now := rulePool(nil,
		config.ScheduleRule{Name: "heavy", Models: []string{"trainer"}, From: "23:00", To: "07:00"},
		config.ScheduleRule{Apps: []string{"indexer"}, From: "23:00", To: "07:00", LowPriorityOnly: true})

	*now = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	assert.Contains(t, p.HoursHold("trainer", "ip:1", false), "heavy")
	assert.NotEmpty(t, p.HoursHold("embed", "key:indexer", true))
	assert.NotEmpty(t, p.HoursHold("embed", "ip:1|indexer", true))
	assert.Empty(t, p.HoursHold("embed", "key:indexer", false), "someone is waiting")
	assert.Empty(t, p.HoursHold("embed", "key:other", true))

	*now = time.Date(2026, 1, 1, 23, 30, 0, 0, time.UTC)
	assert.Empty(t, p.HoursHold("trainer", "", false))

	p.timezone = "America/Detroit" // 23:30 UTC is 18:30 there
	assert.NotEmpty(t, p.HoursHold("trainer", "", false))
}

func TestPool_AReloadDropsWhatNoRuleAsksFor(t *testing.T) {
	p, now := rulePool(map[string]float64{"reload": 30},
		config.ScheduleRule{Models: []string{"reload"}, KeepMinutes: 30, SaveContext: true})
	p.OnClientStart("reload", "", false)
	p.OnClientDone("reload", "")

	shorter, at := newTestPool(40, map[string]float64{"reload": 30})
	shorter.initRules(config.PoolConfig{Rules: []config.ScheduleRule{{Models: []string{"reload"}, KeepMinutes: 5}}})
	*at = now.Add(time.Minute)
	assert.NotEmpty(t, shorter.KeptFrom("x", "", []string{"reload"}))
	assert.False(t, shorter.savesOnSwap("reload"), "saving chats was unticked")
	*at = now.Add(6 * time.Minute)
	assert.Empty(t, shorter.KeptFrom("x", "", []string{"reload"}), "the shorter time holds")

	gone, at2 := newTestPool(40, map[string]float64{"reload": 30})
	gone.initRules(config.PoolConfig{Rules: []config.ScheduleRule{{Models: []string{"other"}, KeepMinutes: 30}}})
	*at2 = *now
	assert.Empty(t, gone.KeptFrom("x", "", []string{"reload"}), "its rule was removed")
}
