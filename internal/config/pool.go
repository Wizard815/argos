package config

import (
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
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
	if pool.ReserveGiB == 0 {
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

	if err := validatePoolNodes(&pool.Nodes, config); err != nil {
		return err
	}
	if err := validatePoolRPC(&pool.RPC, config); err != nil {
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
	return nil
}

// machineName matches a node name as argos-node accepts it.
var machineName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

func validMachines(where string, list []string) ([]string, error) {
	var out []string
	for _, m := range list {
		m = strings.TrimSpace(m)
		if m == "each" {
			return []string{"each"}, nil // one copy on every machine: nothing else applies
		}
		if m != "local" && m != "*" && !machineName.MatchString(m) {
			return nil, fmt.Errorf("%s: %q is not a machine: use local, *, each or a node name (lower case letters, digits, - and _)", where, m)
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
	if slices.Contains(def, "each") {
		return fmt.Errorf("routing.router.settings.pool.nodes.default: each is for one model at a time (nodes.models or Runs on), not for every model")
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

// rpcNodeWorker is a worker an argos-node reports: <node>/<port>.
var rpcNodeWorker = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}/[0-9]{1,5}$`)

// rpcWorkerName is a worker's name in rpc.workers.
var rpcWorkerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

func validatePoolRPC(r *PoolRPCConfig, config *Config) error {
	const where = "routing.router.settings.pool.rpc"
	for name, w := range r.Workers {
		if !rpcWorkerName.MatchString(name) {
			return fmt.Errorf("%s.workers: %q is not a worker name: use letters, digits, ., - and _", where, name)
		}
		w.Address = strings.TrimSpace(w.Address)
		host, port, err := net.SplitHostPort(w.Address)
		if err != nil || host == "" || port == "" {
			return fmt.Errorf("%s.workers.%s: address %q must be host:port, e.g. 192.168.20.6:50052", where, name, w.Address)
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%s.workers.%s: port %q is not a port number", where, name, port)
		}
		if w.GiB < 0 {
			return fmt.Errorf("%s.workers.%s.gib must be >= 0", where, name)
		}
		r.Workers[name] = w
	}
	models := make(map[string][]string, len(r.Models))
	for id, list := range r.Models {
		real, found := config.RealModelName(id)
		if !found {
			return fmt.Errorf("%s.models references unknown model %q", where, id)
		}
		var clean []string
		for _, w := range list {
			w = strings.TrimSpace(w)
			_, named := r.Workers[w]
			if !named && !rpcNodeWorker.MatchString(w) {
				return fmt.Errorf("%s.models.%s: %q is not in rpc.workers and is not <node>/<port>", where, id, w)
			}
			if !slices.Contains(clean, w) {
				clean = append(clean, w)
			}
		}
		if len(clean) > 0 {
			models[real] = clean
		}
	}
	r.Models = models
	return nil
}
