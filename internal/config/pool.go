package config

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // pool.timezone works in a container with no zone files
)

// validatePool checks routing.router.settings.pool, fills in its defaults and
// resolves persistent aliases to real model IDs.
func validatePool(config *Config) error {
	pool := &config.Routing.Router.Settings.Pool

	if pool.VRAMGiB < 0 {
		return fmt.Errorf("routing.router.settings.pool.vramGiB must be >= 0")
	}
	switch pool.Placement {
	case "":
		pool.Placement = "auto"
	case "auto", "off":
	default:
		return fmt.Errorf("routing.router.settings.pool.placement: unknown value %q (valid: auto, off)", pool.Placement)
	}
	for i, c := range pool.Cards {
		if c <= 0 {
			return fmt.Errorf("routing.router.settings.pool.cards[%d] must be > 0", i)
		}
	}
	if len(pool.Cards) > 0 && pool.VRAMGiB != 0 {
		return fmt.Errorf("routing.router.settings.pool: set vramGiB or cards, not both")
	}
	if pool.ReserveGiB < 0 {
		return fmt.Errorf("routing.router.settings.pool.reserveGiB must be >= 0")
	}
	if !pool.Reserve {
		pool.ReserveGiB = 0 // the reserve is off: kept in the config, not applied
	} else if pool.ReserveGiB == 0 {
		pool.ReserveGiB = PoolDefaultReserveGiB
	}
	if pool.ProtectSeconds < 0 {
		return fmt.Errorf("routing.router.settings.pool.protectSeconds must be >= 0")
	}
	if pool.ProtectWaitSeconds != nil && *pool.ProtectWaitSeconds < 0 {
		return fmt.Errorf("routing.router.settings.pool.protectWaitSeconds must be >= 0")
	}
	if pool.MaxWaitSeconds != nil && *pool.MaxWaitSeconds < 0 {
		return fmt.Errorf("routing.router.settings.pool.maxWaitSeconds must be >= 0")
	}
	if pool.ProtectSeconds == 0 {
		pool.ProtectSeconds = PoolDefaultProtectSeconds
	}

	sizes := make(map[string]float64, len(pool.Sizes))
	for id, gib := range pool.Sizes {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("routing.router.settings.pool.sizes references unknown model %q", id)
		}
		if gib <= 0 {
			return fmt.Errorf("routing.router.settings.pool.sizes.%s must be > 0", id)
		}
		sizes[real] = gib
	}
	pool.Sizes = sizes

	resolved := make([]string, 0, len(pool.Persistent))
	for _, id := range pool.Persistent {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("routing.router.settings.pool.persistent references unknown model %q", id)
		}
		resolved = append(resolved, real)
	}
	pool.Persistent = resolved

	af := &pool.AnswerFirst
	if af.MinPromptTokens < 0 || af.MaxWaitSeconds < 0 || af.StallSeconds < 0 || af.AutoMaxWaitSeconds < 0 {
		return fmt.Errorf("routing.router.settings.pool.answerFirst: minPromptTokens, maxWaitSeconds, stallSeconds and autoMaxWaitSeconds must be >= 0")
	}
	if af.MinPromptTokens == 0 {
		af.MinPromptTokens = AnswerFirstDefaultMinPromptTokens
	}
	if af.MaxWaitSeconds == 0 {
		af.MaxWaitSeconds = AnswerFirstDefaultMaxWaitSeconds
	}
	models := make([]string, 0, len(af.Models))
	for _, id := range af.Models {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("routing.router.settings.pool.answerFirst.models references unknown model %q", id)
		}
		models = append(models, real)
	}
	af.Models = models

	serial := make([]string, 0, len(pool.OneAtATime))
	for _, id := range pool.OneAtATime {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("routing.router.settings.pool.oneAtATime references unknown model %q", id)
		}
		serial = append(serial, real)
	}
	pool.OneAtATime = serial

	cpu := make([]string, 0, len(pool.CPUFallback))
	for _, id := range pool.CPUFallback {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("routing.router.settings.pool.cpuFallback references unknown model %q", id)
		}
		cpu = append(cpu, real)
	}
	pool.CPUFallback = cpu

	if a := &pool.AutoHold; a.HotRequests < 0 || a.HotMinutes < 0 || (a.IdleSeconds != nil && *a.IdleSeconds < 0) || (a.GiveUpSeconds != nil && *a.GiveUpSeconds < 0) {
		return fmt.Errorf("routing.router.settings.pool.autoHold: hotRequests, hotMinutes, idleSeconds and giveUpSeconds must be >= 0")
	}
	for i := range pool.Rules {
		r := &pool.Rules[i]
		where := fmt.Sprintf("routing.router.settings.pool.rules[%d]", i)
		if len(r.Models) == 0 && len(r.Apps) == 0 {
			return fmt.Errorf("%s: set models, apps or both", where)
		}
		models, err := realModels(config, where+".models", r.Models)
		if err != nil {
			return err
		}
		r.Models = models
		if r.KeepMinutes < 0 {
			return fmt.Errorf("%s.keepMinutes must be >= 0", where)
		}
		if (r.From == "") != (r.To == "") {
			return fmt.Errorf("%s: set both from and to, or neither", where)
		}
		for _, v := range []string{r.From, r.To} {
			if _, err := time.Parse("15:04", v); v != "" && err != nil {
				return fmt.Errorf("%s: %q is not a time as HH:MM", where, v)
			}
		}
	}
	if pool.Timezone != "" {
		if _, err := time.LoadLocation(pool.Timezone); err != nil {
			return fmt.Errorf("routing.router.settings.pool.timezone: unknown time zone %q", pool.Timezone)
		}
	}

	if err := validatePoolNodes(&pool.Nodes, config); err != nil {
		return err
	}

	sg := &pool.ShareGuard
	if sg.MaxSlowdownPercent < 0 || sg.MaxSlowdownPercent > 99 || sg.MaxWaitSeconds < 0 {
		return fmt.Errorf("routing.router.settings.pool.shareGuard: maxSlowdownPercent must be 0-99 and maxWaitSeconds >= 0")
	}
	if sg.MaxSlowdownPercent == 0 {
		sg.MaxSlowdownPercent = ShareGuardDefaultMaxSlowdownPercent
	}
	if sg.MaxWaitSeconds == 0 {
		sg.MaxWaitSeconds = ShareGuardDefaultMaxWaitSeconds
	}

	dg := &pool.DipGuard
	if dg.MaxDipPercent < 0 || dg.MaxDipPercent > 99 || dg.MinChats < 0 || dg.MaxWaitSeconds < 0 {
		return fmt.Errorf("routing.router.settings.pool.dipGuard: maxDipPercent must be 0-99, minChats and maxWaitSeconds >= 0")
	}
	if dg.MaxDipPercent == 0 {
		dg.MaxDipPercent = DipGuardDefaultMaxDipPercent
	}
	if dg.MinChats == 0 {
		dg.MinChats = DipGuardDefaultMinChats
	}
	if dg.MaxWaitSeconds == 0 {
		dg.MaxWaitSeconds = DipGuardDefaultMaxWaitSeconds
	}

	bg := &pool.BusyGuard
	if bg.MinBusyPercent < 0 || bg.MinBusyPercent > 100 {
		return fmt.Errorf("routing.router.settings.pool.busyGuard: minBusyPercent must be 0-100")
	}
	if bg.MinBusyPercent == 0 {
		bg.MinBusyPercent = BusyGuardDefaultMinBusyPercent
	}
	return nil
}

// realModels resolves aliases to model IDs, refusing unknown ones.
func realModels(config *Config, where string, ids []string) ([]string, error) {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		real, found := config.RealModelName(id)
		if !found {
			return nil, fmt.Errorf("%s references unknown model %q", where, id)
		}
		out = append(out, real)
	}
	return out, nil
}

// machineName matches a node name as argos-node accepts it.
var machineName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func validMachines(where string, list []string) ([]string, error) {
	var out []string
	for _, m := range list {
		m = strings.TrimSpace(m)
		if m != "local" && m != "*" && !machineName.MatchString(m) {
			return nil, fmt.Errorf("%s: %q is not a machine: use local, * or a node name (lower case letters, digits, - and _)", where, m)
		}
		if !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out, nil
}

func validatePoolNodes(n *PoolNodesConfig, config *Config) error {
	def, err := validMachines("routing.router.settings.pool.nodes.default", n.Default)
	if err != nil {
		return err
	}
	if len(def) == 0 {
		def = []string{"local"}
	}
	n.Default = def
	models := make(map[string][]string, len(n.Models))
	for id, list := range n.Models {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("routing.router.settings.pool.nodes.models references unknown model %q", id)
		}
		clean, err := validMachines("routing.router.settings.pool.nodes.models."+id, list)
		if err != nil {
			return err
		}
		if len(clean) > 0 {
			models[real] = clean
		}
	}
	n.Models = models
	return nil
}
