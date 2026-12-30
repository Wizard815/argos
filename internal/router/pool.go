package router

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/config"
	"github.com/Wizard815/Argos/internal/gpumem"
	"github.com/Wizard815/Argos/internal/logmon"
	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/Wizard815/Argos/internal/process"
)

// Placer is implemented by routers that choose which GPUs a model runs on.
// Placement returns the HIP_VISIBLE_DEVICES ids picked for a model about to
// start, or nil when the router has no opinion.
type Placer interface {
	Placement(modelID string) []string
}

// Pool is a router where every model belongs to one shared pool. Models load
// side by side while their VRAM fits; a model is evicted only when a new one
// does not fit, and then the cheapest, least recently used, idle model goes
// first. When per-card sizes are known each model is also placed on the card
// (or cards) with room, so the cards work independently.
type Pool struct {
	*baseRouter
	swapper *poolSwapper
}

func NewPool(conf config.Config, proxylog, upstreamlog *logmon.Monitor) (*Pool, error) {
	swapper := newPoolSwapper(conf, proxylog, gpumem.Detect)
	swapper.nodes = nodes.Default

	processes := make(map[string]process.Process, len(conf.Models))
	base, err := newBaseRouter("pool", conf, processes, proxylog, swapper)
	if err != nil {
		return nil, fmt.Errorf("creating base router: %w", err)
	}

	for mid, modelCfg := range conf.Models {
		procLog := logmon.NewWriter(Prefills.Tap(mid, upstreamlog))
		p, err := process.New(base.procCtx, mid, modelCfg, procLog, proxylog)
		if err != nil {
			base.shutdownFn()
			base.procCancel()
			return nil, fmt.Errorf("creating process for %q: %w", mid, err)
		}
		processes[mid] = p
	}

	base.savesOnSwap = swapper.savesOnSwap
	r := &Pool{baseRouter: base, swapper: swapper}
	go base.run()
	go r.watchOutside(base.shutdownCtx)
	go r.watchGone(base.shutdownCtx)
	return r, nil
}

// Placement implements Placer.
func (r *Pool) Placement(modelID string) []string {
	return r.swapper.placement(modelID)
}

// OnCPU reports whether the pool started the model on the CPU because it did
// not fit on the GPUs (routing.router.settings.pool.cpuFallback).
func (r *Pool) OnCPU(modelID string) bool {
	return r.swapper.runsOnCPU(modelID)
}

// PlacementCarrier is implemented by routers whose placement has to survive a
// hot reload. A reload builds a new router and carries the running children
// across; without this the new pool knows nothing about where they are and
// plans as if each one were spread over every card.
type PlacementCarrier interface {
	Placements(ids []string) map[string][]string
	RestorePlacements(placed map[string][]string)
}

// Placements implements PlacementCarrier.
func (r *Pool) Placements(ids []string) map[string][]string {
	out := make(map[string][]string, len(ids))
	for _, id := range ids {
		if cards := r.swapper.placement(id); len(cards) > 0 {
			out[id] = cards
		}
	}
	return out
}

// RestorePlacements implements PlacementCarrier. Cards this pool does not have
// are dropped: the card list can change in the same reload.
func (r *Pool) RestorePlacements(placed map[string][]string) {
	r.swapper.restore(placed)
}

func (p *poolSwapper) restore(placed map[string][]string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.cards) == 0 {
		return
	}
	have := make(map[string]bool, len(p.cards))
	for _, c := range p.allCards() {
		have[c.id] = true
	}
	for id, cards := range placed {
		var keep []string
		for _, c := range cards {
			if have[c] {
				keep = append(keep, c)
			}
		}
		if len(keep) > 0 {
			p.placed[id] = keep
		}
	}
}

// poolCard is one GPU in the pool.
type poolCard struct {
	id      string
	cap     float64 // GiB a model may use: the card's VRAM minus its share of the reserve
	node    string  // "" on this machine, else the argos-node it belongs to
	reserve float64 // the part of the card's use the reserve covers
}

// poolSwapper is the pool's eviction and placement policy. It implements
// scheduler.UsageObserver so it knows which models are busy, when each was
// last used and how long each took to load.
//
// The scheduler drives it from the run-loop goroutine, but process launch and
// the status API read it from other goroutines, so mu guards busy, lastUsed,
// loadTime and placed. Methods named ...Locked, and the helpers they call,
// expect mu to be held; none of them take it again, because a nested RLock
// can deadlock behind a waiting writer.
type poolSwapper struct {
	logger  *logmon.Monitor
	budget  float64 // usable GiB across the pool: VRAM minus the reserve
	protect time.Duration
	// nodeReserve applies each GPU node's own reserve to its cards (pool reserve on)
	nodeReserve bool
	persistent  map[string]bool
	sizes       map[string]float64 // GiB; 0 means unknown
	pins        map[string][]string
	spread      map[string]bool // placed on every allowed card, not on the one with room
	even        map[string]bool // ...and divided into equal shares, as --split-mode tensor does

	// cards is empty when per-card sizes are unknown; the pool then plans by
	// budget alone and never places. They are this machine's cards; the
	// cards of connected nodes come from nodes (see allCards).
	cards []poolCard

	// nodes is the registry of other machines (argos-node); nil plans with
	// this machine only. machines is each model's configured list of
	// machines, modelFile its -m path, used to check a node has the file.
	nodes       *nodes.Registry
	machines    map[string][]string
	defMachines []string
	modelFile   map[string]string
	// nodeOnly models have no -m file on this machine: their file is only on
	// a node, so they never run here (see machinesFor).
	nodeOnly map[string]bool
	// launcher is the remote-llama backend a model's own command starts on;
	// launchers is which backends reach which node (pool_offline.go).
	launcher  map[string]string
	launchers map[string][]string

	mu     sync.RWMutex
	placed map[string][]string // model -> card ids chosen at its last swap
	// shares is the GiB a split model (one copy over several PCs, RPC) holds
	// on each of its cards: llama.cpp splits by free memory, not evenly.
	shares map[string]map[string]float64
	// failedOn is when a model last failed to load on each machine; the pool
	// tries its other machines first for failCooldown (see machinesFor).
	failedOn map[string]map[string]time.Time
	// retry is set when a load failed and the model has another machine to
	// try: the scheduler sends its waiting requests round again.
	retry map[string]bool

	// cpuFallback models run on the CPU when they do not fit beside what is
	// loaded, instead of evicting it; onCPU is the ones running that way now.
	cpuFallback map[string]bool
	onCPU       map[string]bool
	cpuOnly     map[string]bool // set to run on the CPU by its own command (CPU only, -ngl 0)

	// outside is the VRAM per card held by something other than Argos's
	// running models (another app), read live; see outside.go.
	outside      map[string]float64
	outsideHist  map[string][]float64
	argosSeen    map[string]time.Time // when each card last held one of Argos's models
	loadingSince map[string]time.Time // models whose swap is committed and whose process is not up yet
	reserveShare float64              // each card's part of reserveGiB, which covers the first of it

	// the busy guard (busycards.go): compute use per card, read live
	busyGuard bool
	busyMin   float64              // % busy with other work that marks a card busy
	busyLive  map[string]float64   // the last reading
	busyHist  map[string][]float64 // the last readings taken while Argos was not working on the card
	busyAt    map[string]time.Time // when the last of those was taken

	// hold-back (holdback.go): a hot or overloaded PC is skipped for "auto" models
	holdBack                   bool
	holdTemp, holdCPU, holdRAM float64

	auto autoHold // auto mode (autohold.go)

	// schedule rules (rules.go)
	rules    []config.ScheduleRule
	timezone string
	uses     map[string]ruleUse

	busy     map[string]int
	lastUsed map[string]time.Time
	// protectWaits: a model used within protect is not unloaded for another
	// model's request; that request waits (scheduler.StaysLoaded)
	protectWaits bool
	// protectWait: how long that wait lasts after the model's last prompt
	// (the gap between a chat's prompts); maxWait: how long any request waits
	// for it at most, however busy it keeps (0 = no limit)
	protectWait time.Duration
	maxWait     time.Duration
	loadTime    map[string]time.Duration

	now func() time.Time
}

// newPoolSwapper builds the swapper from the pool config. detect lists the
// installed cards; it is consulted only when placement is on and the config
// gives no card sizes.
func newPoolSwapper(conf config.Config, logger *logmon.Monitor, detect func() ([]gpumem.Card, string)) *poolSwapper {
	pc := conf.Routing.Router.Settings.Pool

	var cards []gpumem.Card
	switch {
	case len(pc.Cards) > 0:
		for i, g := range pc.Cards {
			cards = append(cards, gpumem.Card{ID: strconv.Itoa(i), TotalGiB: g})
		}
	case pc.Placement != "off" && pc.VRAMGiB == 0:
		var source string
		cards, source = detect()
		if source == "sysfs" {
			logger.Warnf("pool: rocm-smi is unavailable, so cards are numbered 0..n-1 in /sys/class/drm order, which is HIP's usual order. Set routing.router.settings.pool.cards to be sure")
		}
	}

	total := pc.VRAMGiB
	if len(cards) > 0 {
		total = 0
		for _, c := range cards {
			total += c.TotalGiB
		}
	}
	if total == 0 {
		total = detectVRAMGiB(drmSysfsRoot)
	}
	if total > 0 {
		logger.Infof("pool: %.1f GiB of VRAM across %d card(s), %.1f GiB reserved", total, len(cards), pc.ReserveGiB)
	} else {
		logger.Warnf("pool: could not detect VRAM; set routing.router.settings.pool.vramGiB. Until then every model runs alone")
	}

	p := &poolSwapper{
		logger:      logger,
		budget:      total - pc.ReserveGiB,
		protect:     time.Duration(pc.ProtectSeconds) * time.Second,
		persistent:  make(map[string]bool, len(pc.Persistent)),
		sizes:       make(map[string]float64, len(conf.Models)),
		pins:        make(map[string][]string),
		spread:      make(map[string]bool),
		even:        make(map[string]bool),
		placed:      make(map[string][]string),
		cpuFallback: make(map[string]bool, len(pc.CPUFallback)),
		onCPU:       make(map[string]bool),
		cpuOnly:     make(map[string]bool),
		outside:     make(map[string]float64),
		outsideHist: make(map[string][]float64),
		busyGuard:   pc.BusyGuard.On(),
		busyMin:     float64(pc.BusyGuard.MinBusyPercent),
		busyLive:    make(map[string]float64),
		busyHist:    make(map[string][]float64),
		busyAt:      make(map[string]time.Time),
		busy:        make(map[string]int),
		lastUsed:    make(map[string]time.Time),
		loadTime:    make(map[string]time.Duration),
		now:         time.Now,
		machines:    make(map[string][]string),
		modelFile:   make(map[string]string),
		nodeOnly:    make(map[string]bool),
		defMachines: pc.MachinesFor(""),
		nodeReserve: pc.Reserve,
		launcher:    make(map[string]string),
		launchers:   pc.Nodes.Launchers,
	}
	if p.busyMin <= 0 {
		p.busyMin = config.BusyGuardDefaultMinBusyPercent
	}
	p.holdBack = pc.HoldBack.On()
	p.holdTemp, p.holdCPU, p.holdRAM = pc.HoldBack.Limits()
	p.protectWaits = pc.ProtectWaits == nil || *pc.ProtectWaits
	p.protectWait = config.PoolDefaultProtectWait
	if pc.ProtectWaitSeconds != nil {
		p.protectWait = time.Duration(*pc.ProtectWaitSeconds) * time.Second
	}
	p.maxWait = config.PoolDefaultMaxWait
	if pc.MaxWaitSeconds != nil {
		p.maxWait = time.Duration(*pc.MaxWaitSeconds) * time.Second
	}
	if pc.Placement != "off" {
		for _, c := range cards {
			share := pc.ReserveGiB / float64(len(cards))
			p.cards = append(p.cards, poolCard{id: c.ID, cap: max(c.TotalGiB-share, 0), reserve: share})
		}
		if len(cards) > 0 {
			p.reserveShare = pc.ReserveGiB / float64(len(cards))
		}
		lastOutsideMu.Lock()
		for k, v := range lastOutside {
			p.outside[k] = v
		}
		lastOutsideMu.Unlock()
	}
	for _, id := range pc.Persistent {
		p.persistent[id] = true
	}
	p.initRules(pc)
	p.initAutoHold(conf, pc.AutoHold)
	for _, id := range pc.CPUFallback {
		p.cpuFallback[id] = true
	}
	for id, mc := range conf.Models {
		// only its own list: a model without one follows the Cluster page's
		// default, then the config default (pickFor)
		if m := pc.Nodes.Models[id]; len(m) > 0 {
			p.machines[id] = m
		}
		if b := launcherOf(mc.Cmd); b != "" {
			p.launcher[id] = b
		}
		if argv, err := mc.SanitizedCommand(); err == nil {
			p.modelFile[id] = modelFileArg(argv)
			if f := p.modelFile[id]; strings.HasSuffix(strings.ToLower(f), ".gguf") {
				if _, err := os.Stat(f); errors.Is(err, os.ErrNotExist) {
					p.nodeOnly[id] = true
				}
			}
		}
		p.sizes[id] = modelVRAMGiB(mc)
		if mc.VRAM <= 0 && pc.Sizes[id] > 0 {
			p.sizes[id] = pc.Sizes[id]
		}
		if p.sizes[id] == 0 {
			logger.Warnf("pool: unknown VRAM size for %s; set its vram to let it share the GPUs", id)
		}
		if cpuOnly(mc.Cmd, mc.Env) {
			p.cpuOnly[id] = true
			continue // no VRAM, no cards
		}
		pin := hipPin(mc.Env)
		if len(pin) > 0 {
			p.pins[id] = pin
		}
		// Pinned to several cards, or told to split a tensor or row across GPUs: the
		// model is meant to use more than one card, so one with room is not enough.
		if len(pin) > 1 || splitsAcrossCards(mc.Cmd) {
			p.spread[id] = true
			if splitsEvenly(mc.Cmd) {
				p.even[id] = true
			}
		}
	}
	return p
}

// splitAcross matches -sm / --split-mode tensor or row: the modes that share
// each layer across GPUs. layer (llama-server's default) and none do not ask
// for more than one card, so the pool may still fit those on one.
var splitAcross = regexp.MustCompile(`(?:^|\s)(?:-sm|--split-mode)(?:\s+|=)(?:tensor|row)(?:\s|$)`)

func splitsAcrossCards(cmd string) bool {
	return splitAcross.MatchString(cmd)
}

// splitEven matches --split-mode tensor, the one mode that divides the model
// into equal shares whatever memory each card has. llama.cpp's docs: with no
// --tensor-split, "layer/row use automatic splitting proportional to memory,
// while tensor splits tensor segments evenly". So tensor needs an equal share
// free on every card; layer and row need the cards' free space together to
// cover the model, and llama.cpp weighs them when it picks the cut points.
var splitEven = regexp.MustCompile(`(?:^|\s)(?:-sm|--split-mode)(?:\s+|=)tensor(?:\s|$)`)

func splitsEvenly(cmd string) bool {
	return splitEven.MatchString(cmd)
}

// totalFree is the free space the cards have together.
func totalFree(cards []poolCard, free func(poolCard) float64) float64 {
	total := 0.0
	for _, c := range cards {
		total += free(c)
	}
	return total
}

// noGPULayers matches -ngl 0 / --n-gpu-layers 0: every layer stays on the CPU.
var noGPULayers = regexp.MustCompile(`(?:^|\s)(?:-ngl|--n-gpu-layers|--gpu-layers)(?:\s+|=)0(?:\s|$)`)

// cpuOnly reports whether a model is set to run on the CPU: no GPU visible to
// it (HIP_ or CUDA_VISIBLE_DEVICES=-1, the Builder's "CPU only") or no layer
// on the GPU (-ngl 0). Such a model holds no VRAM and is never placed.
func cpuOnly(cmd string, env []string) bool {
	if noGPULayers.MatchString(cmd) {
		return true
	}
	for _, e := range env {
		for _, k := range []string{"HIP_VISIBLE_DEVICES=", "CUDA_VISIBLE_DEVICES="} {
			if v, ok := strings.CutPrefix(e, k); ok && strings.TrimSpace(v) == "-1" {
				return true
			}
		}
	}
	return false
}

// hipPin returns the card ids a model's env pins with HIP_VISIBLE_DEVICES.
func hipPin(env []string) []string {
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "HIP_VISIBLE_DEVICES="); ok {
			var ids []string
			for _, id := range strings.Split(v, ",") {
				if id = strings.TrimSpace(id); id != "" {
					ids = append(ids, id)
				}
			}
			return ids
		}
	}
	return nil
}

// EvictionFor returns the running models to stop so target fits.
//
//  1. If target fits next to everything running, nothing is evicted.
//  2. Otherwise candidates (running, not persistent) are ranked: idle and
//     unprotected first, then protected (used within protectSeconds), busy
//     last. Within a tier the model that is cheapest to bring back and idle
//     longest goes first.
//  3. Candidates are taken in that order until target fits, then any taken
//     model that is no longer needed to make room is put back.
//
// "Fits" means the pool budget has room and, when per-card sizes are known,
// some card (or set of cards) has room too. A model of unknown size is treated
// as needing the whole pool, which keeps the old "one model at a time"
// behaviour for models the pool cannot measure.
func (p *poolSwapper) EvictionFor(target string, running []string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.evictionForLocked(target, running)
}

func (p *poolSwapper) evictionForLocked(target string, running []string) []string {
	var others []string
	for _, id := range running {
		if id != target {
			others = append(others, id)
		}
	}
	if len(others) == 0 || p.cpuOnly[target] {
		return nil // a CPU-only model takes no room on the GPUs
	}
	if p.offlineWhy(target) != "" {
		return nil // it is not going to start: unload nothing for it
	}
	if ok, _ := p.fits(target, others); ok {
		return nil
	}
	if p.fallsToCPU(target) {
		return nil // it runs on the CPU rather than push anything off the GPUs
	}

	var candidates []string
	for _, id := range others {
		// a model on the CPU holds no VRAM: unloading it frees nothing on the GPUs
		if !p.persistent[id] && !p.onCPU[id] && !p.cpuOnly[id] {
			candidates = append(candidates, id)
		}
	}
	p.rank(candidates)

	var evict []string
	remaining := slices.Clone(others)
	for _, id := range candidates {
		if ok, _ := p.fits(target, remaining); ok {
			break
		}
		evict = append(evict, id)
		remaining = slices.DeleteFunc(remaining, func(r string) bool { return r == id })
	}
	if ok, _ := p.fits(target, remaining); !ok {
		// Even evicting every candidate is not enough. Free all we can and
		// let the load try, but only where target can run: unloading a model
		// on another machine frees nothing for it.
		return slices.DeleteFunc(candidates, func(id string) bool { return !p.sharesMachine(target, id) })
	}

	// Put back anything taken early that the later, larger picks made
	// unnecessary. Walk from the most valuable pick down.
	var kept []string
	for i := len(evict) - 1; i >= 0; i-- {
		trial := append(slices.Clone(remaining), evict[i])
		if ok, _ := p.fits(target, trial); ok {
			remaining = trial
			continue
		}
		kept = append(kept, evict[i])
	}
	sort.Strings(kept)
	return kept
}

// sharesMachine reports whether model id holds memory on a machine target can
// run on.
func (p *poolSwapper) sharesMachine(target, id string) bool {
	if p.nodes == nil || len(p.cards) == 0 {
		return true
	}
	can := map[string]bool{}
	for _, entry := range p.machinesFor(target) {
		m, _ := nodes.SplitMachine(entry)
		if m == nodes.Local {
			m = ""
		}
		can[m] = true
	}
	for _, c := range p.splitCards(target, p.allCards()) {
		can[c.node] = true
	}
	placed := p.placed[id]
	if len(placed) == 0 {
		return can[""] // no recorded placement: it runs here
	}
	for _, c := range placed {
		if node, _ := nodes.SplitCard(c); can[node] {
			return true
		}
	}
	return false
}

// fits reports whether target can run next to the others, and on which cards.
// The card list is nil when the pool has no per-card sizes.
//
// With nodes connected the machines are tried in the order the model lists
// them (machinesFor), and the model goes to the first one where it fits. It
// is never split across machines: llama.cpp runs on one of them.
func (p *poolSwapper) fits(target string, others []string) (bool, []string) {
	if len(p.cards) == 0 {
		used := 0.0
		for _, id := range others {
			used += p.size(id)
		}
		return used+p.size(target) <= p.budget, nil
	}

	all := p.allCards()
	free, models := p.roomBeside(others, all)
	hot := p.hotCards(all)

	if cards := p.splitCards(target, all); len(cards) > 0 {
		// one copy over this machine and the nodes (RPC): the cards together
		// have to hold it, split as llama.cpp does, by free memory
		return fitsOnCards(cards, p.sizes[target], true, false, free, models, hot)
	}

	auto := p.isAuto(target)
	var options []autoOption
	for _, entry := range p.machinesFor(target) {
		m, only := nodes.SplitMachine(entry)
		if len(only) > 0 {
			// cards picked on one machine: only those, and a tensor split when there are several
			need := p.sizes[target]
			if m != nodes.Local {
				need = p.sizeOn(target, m)
			}
			if need == 0 {
				continue
			}
			var cards []poolCard
			for _, c := range all {
				if node, gpu := nodes.SplitCard(c.id); (m == nodes.Local && c.node == "" || c.node == m && node == m) && slices.Contains(only, gpu) {
					cards = append(cards, c)
				}
			}
			if len(cards) == 0 {
				continue
			}
			if ok, ids := fitsOnCards(cards, need, len(cards) > 1 || p.spread[target], p.even[target], free, models, hot); ok {
				if !auto {
					return true, ids
				}
				options = append(options, p.option(m, ids, others, cards, free, hot))
			}
			continue
		}
		if m == nodes.Local {
			if ok, ids := p.fitsLocal(target, others, free, models, hot); ok {
				if !auto {
					return true, ids
				}
				options = append(options, p.option(m, ids, others, p.allowedCards(target), free, hot))
			}
			continue
		}
		need := p.sizeOn(target, m)
		if need == 0 {
			continue // no such file there, or a size the pool cannot know
		}
		var cards []poolCard
		for _, c := range all {
			if c.node == m {
				cards = append(cards, c)
			}
		}
		if ok, ids := fitsOnCards(cards, need, p.spread[target], p.even[target], free, models, hot); ok {
			if !auto {
				return true, ids
			}
			options = append(options, p.option(m, ids, others, cards, free, hot))
		}
	}
	if len(options) == 0 {
		return false, nil
	}
	return true, bestOption(target, options).ids
}

// roomBeside is each card's free GiB with others running, and how many of
// them are on it.
func (p *poolSwapper) roomBeside(others []string, all []poolCard) (func(poolCard) float64, map[string]int) {
	used := make(map[string]float64, len(all))
	models := make(map[string]int, len(all))
	for _, id := range others {
		for _, c := range all {
			if u := p.usage(id, c); u > 0 {
				used[c.id] += u
				models[c.id]++
			}
		}
	}
	return func(c poolCard) float64 { return c.cap - used[c.id] - p.outsideOn(c) }, models
}

// splitShares is what a split model of size GiB holds on each of its cards:
// llama.cpp divides it in proportion to each card's free memory.
func splitShares(cards []poolCard, ids []string, size float64, free func(poolCard) float64) map[string]float64 {
	total := 0.0
	room := map[string]float64{}
	for _, c := range cards {
		if slices.Contains(ids, c.id) {
			room[c.id] = max(free(c), 0)
			total += room[c.id]
		}
	}
	out := make(map[string]float64, len(room))
	for id, r := range room {
		if total > 0 {
			out[id] = size * r / total
		} else {
			out[id] = size / float64(len(room))
		}
	}
	return out
}

// fitsLocal is fits on this machine's cards, where a model's
// HIP_VISIBLE_DEVICES pin and an unknown size apply.
func (p *poolSwapper) fitsLocal(target string, others []string, free func(poolCard) float64, models map[string]int, hot map[string]bool) (bool, []string) {
	allowed := p.allowedCards(target)
	if p.sizes[target] == 0 {
		// Unknown size: it takes every card, so it needs this machine to itself.
		for _, id := range others {
			if !p.onNode(id) && !p.onCPU[id] && !p.cpuOnly[id] {
				return false, cardIDs(allowed)
			}
		}
		return true, cardIDs(allowed)
	}
	return fitsOnCards(allowed, p.sizes[target], p.spread[target], p.even[target], free, models, hot)
}

// fitsOnCards picks the cards of one machine for a model of need GiB. Cards
// in hot are busy with other work (the busy guard): they are picked last.
func fitsOnCards(allowed []poolCard, need float64, spread, even bool, free func(poolCard) float64, models map[string]int, hot map[string]bool) (bool, []string) {
	if len(allowed) == 0 {
		return false, nil
	}
	// Meant for several cards: all the cards it may use.
	if spread && len(allowed) > 1 {
		if even {
			// --split-mode tensor divides the model evenly, so every card has
			// to hold its exact share. Nothing to weigh: it is a hard number.
			share := need / float64(len(allowed))
			for _, c := range allowed {
				if free(c) < share {
					return false, nil
				}
			}
		} else if totalFree(allowed, free) < need {
			// layer and row split in proportion to each card's free memory, so
			// what has to cover the model is the cards together - not an equal
			// share each, which refuses a model the cards have room for as soon
			// as one of them is a little tighter than the other.
			return false, nil
		}
		ids := cardIDs(allowed)
		sortIDs(ids)
		return true, ids
	}

	// One card: one that other work does not keep busy, then the one with
	// the fewest models already on it, so the cards share the load, then the
	// most free room.
	var best *poolCard
	for i := range allowed {
		c := allowed[i]
		if free(c) < need {
			continue
		}
		if best == nil || (!hot[c.id] && hot[best.id]) ||
			(hot[c.id] == hot[best.id] && (models[c.id] < models[best.id] ||
				(models[c.id] == models[best.id] && free(c) > free(*best)))) {
			best = &allowed[i]
		}
	}
	if best != nil {
		return true, []string{best.id}
	}

	// Too big for one card: fill the cards with the most room until their
	// combined free space covers the model.
	//
	// This asked for an equal share on each card instead, and that refused
	// models the cards had room for whenever one of them held less than half.
	// A 44.61 GiB model over cards with 21.94 and 31 GiB free needs 22.31 on
	// the first by that rule - a third of a GiB short - and was turned away
	// with 52.94 GiB free between them. Worse, the pool then evicted a running
	// model to try to make room it did not need.
	//
	// Across cards the total is what matters: llama.cpp decides the layer split
	// when it starts, and it weighs the free memory on each card when it does.
	// Cards busy with other work come after the rest.
	byFree := slices.Clone(allowed)
	sort.SliceStable(byFree, func(i, j int) bool {
		if hot[byFree[i].id] != hot[byFree[j].id] {
			return !hot[byFree[i].id]
		}
		return free(byFree[i]) > free(byFree[j])
	})
	if len(byFree) > 1 {
		total := free(byFree[0])
		for k := 2; k <= len(byFree); k++ {
			total += free(byFree[k-1])
			if total >= need {
				ids := make([]string, k)
				for i := range ids {
					ids[i] = byFree[i].id
				}
				sortIDs(ids)
				return true, ids
			}
		}
	}
	return false, nil
}

// allCards is this machine's cards and every card of a connected node,
// without the ones taken offline.
func (p *poolSwapper) allCards() []poolCard {
	if p.nodes == nil || len(p.cards) == 0 {
		return p.cards
	}
	out := slices.Clone(p.localCards())
	for _, c := range p.nodes.Cards() {
		reserve := c.Reserve
		if !p.nodeReserve {
			reserve = 0 // the pool's reserve is off: a node's own reserve is not applied either
		}
		out = append(out, poolCard{id: c.ID, node: c.Node, cap: max(c.TotalGiB-reserve, 0), reserve: reserve})
	}
	return out
}

// machinesFor is where target may run, in order: the pick from the Nodes
// page, else its configured list. "*" is every connected node.
func (p *poolSwapper) machinesFor(target string) []string {
	return p.skipFailed(target, p.machinesForAll(target))
}

// failCooldown is how long a machine a model failed to load on is tried
// last for that model.
const failCooldown = 5 * time.Minute

// skipFailed drops the machines target failed to load on within
// failCooldown, unless that leaves none: then it tries them all again.
func (p *poolSwapper) skipFailed(target string, ms []string) []string {
	bad := p.failedOn[target]
	if len(bad) == 0 || len(ms) < 2 {
		return ms
	}
	now := p.now()
	var out []string
	for _, m := range ms {
		base, _ := nodes.SplitMachine(m)
		if t, ok := bad[base]; !ok || now.Sub(t) >= failCooldown {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return ms
	}
	return out
}

// machinesForAll is machinesFor before failed machines are skipped. It is
// empty only when what is offline leaves target nowhere to run.
func (p *poolSwapper) machinesForAll(target string) []string {
	if p.nodes == nil {
		return []string{nodes.Local}
	}
	return p.withoutOffline(target, p.listedMachines(target))
}

// listedMachines is where target's pick or config lets it run, whether or not
// those machines are offline.
func (p *poolSwapper) listedMachines(target string) []string {
	list := p.pickFor(target)
	if len(list) == 0 {
		return []string{nodes.Local}
	}
	if slices.Contains(list, nodes.Auto) {
		return p.autoMachines(target)
	}
	out := p.nodes.Expand(list)
	if p.nodeOnly[target] {
		return p.nodeOnlyMachines(target, out)
	}
	if slices.Contains(out, nodes.Local) {
		return out
	}
	for _, m := range out {
		if base, _ := nodes.SplitMachine(m); base == nodes.Local || p.sizeOn(target, base) > 0 {
			return out
		}
	}
	// None of its machines is connected with the model file: run it here
	// rather than not at all (the second PC is off, say).
	return append(out, nodes.Local)
}

// splitCards is the cards a split model runs over: this machine's (its pin
// applies) and those of each node in its split that is online and lends its
// GPUs over RPC. Nil when the model is not split, or no node can take part,
// so it plans as a model of this machine alone.
func (p *poolSwapper) splitCards(target string, all []poolCard) []poolCard {
	if p.nodes == nil || p.nodeOnly[target] || p.cpuOnly[target] || p.sizes[target] == 0 {
		return nil
	}
	ms := p.nodes.Split(target)
	if len(ms) < 2 {
		return nil
	}
	out := slices.Clone(p.allowedCards(target))
	if len(out) == 0 {
		return nil // llama-server runs here, and every card here is offline
	}
	joined := false
	for _, m := range ms[1:] {
		n, ok := p.nodes.Get(m)
		if !ok || !n.Online || n.Disabled || n.TakenOffline || !n.RPC {
			continue
		}
		for _, c := range all {
			if c.node == m {
				out = append(out, c)
				joined = true
			}
		}
	}
	if !joined {
		return nil
	}
	return out
}

// pickFor is target's list of machines before it is expanded: its pick from
// the Cluster page, else its own config list, else the default picked on the
// Cluster page, else the config default.
func (p *poolSwapper) pickFor(target string) []string {
	if pick := p.nodes.Pref(target); len(pick) > 0 {
		return pick
	}
	if list := p.machines[target]; len(list) > 0 {
		return list
	}
	if def := p.nodes.DefaultPick(); len(def) > 0 {
		return def
	}
	return p.defMachines
}

// isAuto reports whether Argos chooses target's machine (nodes.Auto).
func (p *poolSwapper) isAuto(target string) bool {
	return p.nodes != nil && slices.Contains(p.pickFor(target), nodes.Auto)
}

// autoMachines is every machine an "auto" model can run on: this one (unless
// its file is only on nodes) and each online node with the file. fits scores
// them rather than taking the first.
func (p *poolSwapper) autoMachines(target string) []string {
	// a model spread or split over this machine's cards, or pinned to some of
	// them, is a model for this machine's cards (a tensor split over the MI50s)
	if !p.nodeOnly[target] && (p.spread[target] || p.even[target] || len(p.pins[target]) > 0) {
		return []string{nodes.Local}
	}
	var out []string
	if !p.nodeOnly[target] {
		out = append(out, nodes.Local)
	}
	for _, n := range p.nodes.Online() {
		if p.sizeOn(target, n.Name) > 0 {
			out = append(out, n.Name)
		}
	}
	if len(out) == 0 {
		return []string{nodes.Local}
	}
	return out
}

// nodeOnlyMachines is where a model whose file is not on this machine may
// run: the nodes in its list that have the file, in order, else every online
// node that has it. This machine is left out, since llama-server cannot open
// a file that is not there; it stays only when no node has the file, so the
// start fails with llama-server's own "file not found".
func (p *poolSwapper) nodeOnlyMachines(target string, listed []string) []string {
	var out []string
	for _, m := range listed {
		if base, _ := nodes.SplitMachine(m); base != nodes.Local && p.sizeOn(target, base) > 0 {
			out = append(out, m)
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, n := range p.nodes.Online() {
		if p.sizeOn(target, n.Name) > 0 {
			out = append(out, n.Name)
		}
	}
	if len(out) > 0 {
		return out
	}
	return []string{nodes.Local}
}

// sizeOn is the GiB target needs on node m: its configured or estimated
// size, else an estimate from the node's copy of the file. 0 when the node
// does not have the file, so the model cannot run there.
func (p *poolSwapper) sizeOn(target, m string) float64 {
	if p.nodes == nil || p.cpuOnly[target] {
		return 0
	}
	file := p.modelFile[target]
	if file == "" {
		return 0
	}
	bytes, ok := p.nodes.HasFile(m, file)
	if !ok {
		return 0
	}
	if s := p.sizes[target]; s > 0 {
		return s
	}
	// a split GGUF: the node's copy of every shard counts, not just the first
	if sm := shardPattern.FindStringSubmatch(filepath.Base(file)); sm != nil {
		n, _ := strconv.Atoi(sm[3])
		dir := filepath.Dir(file)
		for i := 2; i <= n; i++ {
			if b, ok := p.nodes.HasFile(m, filepath.Join(dir, fmt.Sprintf("%s-%05d-of-%s.gguf", sm[1], i, sm[3]))); ok {
				bytes += b
			}
		}
	}
	if bytes <= 0 {
		return 0
	}
	return float64(bytes)/(1<<30)*1.2 + 1
}

// tryAnywayCards is where target loads when it fits nowhere even after the
// evictions: the load is tried and llama-server says whether it fits. A model
// whose list leaves this machine out tries the first of its nodes that has
// its file, so it is not counted on (and run against) this machine's cards
// when its own size guess is only too high for the node.
func (p *poolSwapper) tryAnywayCards(target string) []string {
	ms := p.machinesFor(target)
	if p.nodes != nil && len(ms) > 0 && !slices.Contains(ms, nodes.Local) {
		auto := p.isAuto(target)
		for _, m := range ms {
			if p.sizeOn(target, m) == 0 {
				continue
			}
			if auto && !p.canHold(target, m) {
				continue // Argos chose the PCs: never one whose cards together are too small
			}
			var ids []string
			for _, c := range p.allCards() {
				if c.node == m {
					ids = append(ids, c.id)
				}
			}
			if len(ids) > 0 {
				return ids
			}
		}
	}
	return cardIDs(p.allowedCards(target))
}

// onNode reports whether id was placed on another machine.
func (p *poolSwapper) onNode(id string) bool {
	for _, c := range p.placed[id] {
		if n, _ := nodes.SplitCard(c); n != "" {
			return true
		}
	}
	return false
}

// allowedCards is the cards target may use: the ones its HIP_VISIBLE_DEVICES
// pin names, or every card. A card taken offline is never among them: a model
// pinned to one moves to the cards that are left.
func (p *poolSwapper) allowedCards(target string) []poolCard {
	cards := p.localCards()
	pin := p.pins[target]
	if len(pin) == 0 {
		return cards
	}
	var out []poolCard
	for _, c := range cards {
		if slices.Contains(pin, c.id) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return cards
	}
	return out
}

// usage is the GiB model id holds on card c. A model of unknown size is
// assumed to fill every card; a model with no recorded placement (started
// before the pool knew about it) is assumed spread over all cards.
func (p *poolSwapper) usage(id string, c poolCard) float64 {
	if p.onCPU[id] || p.cpuOnly[id] {
		return 0
	}
	cards := p.placed[id]
	if len(cards) == 0 {
		if c.node != "" {
			return 0 // a model with no placement runs here, not on a node
		}
		if p.sizes[id] == 0 {
			return c.cap
		}
		return p.sizes[id] / float64(len(p.cards))
	}
	if !slices.Contains(cards, c.id) {
		return 0
	}
	if sh, ok := p.shares[id]; ok {
		return sh[c.id]
	}
	size := p.sizes[id]
	if c.node != "" {
		size = p.sizeOn(id, c.node)
	}
	if size == 0 {
		return c.cap
	}
	return size / float64(len(cards))
}

// runsOnCPU reports whether id was started on the CPU (cpu fallback).
func (p *poolSwapper) runsOnCPU(id string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.onCPU[id] || p.cpuOnly[id]
}

// placement returns the cards chosen for id at its last swap, or nil.
func (p *poolSwapper) placement(id string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.placed[id])
}

func cardIDs(cards []poolCard) []string {
	ids := make([]string, len(cards))
	for i, c := range cards {
		ids[i] = c.id
	}
	return ids
}

// sortIDs orders card ids by machine (this one first), then by number.
func sortIDs(ids []string) {
	sort.Slice(ids, func(i, j int) bool {
		ni, gi := nodes.SplitCard(ids[i])
		nj, gj := nodes.SplitCard(ids[j])
		if ni != nj {
			return ni < nj
		}
		a, _ := strconv.Atoi(gi)
		b, _ := strconv.Atoi(gj)
		return a < b
	})
}

// modelFileArg returns the -m / --model path in argv, "" when there is none.
func modelFileArg(argv []string) string {
	for i, t := range argv {
		if (t == "-m" || t == "--model") && i+1 < len(argv) {
			return argv[i+1]
		}
		if v, ok := strings.CutPrefix(t, "--model="); ok {
			return v
		}
	}
	return ""
}

// size returns a model's VRAM in GiB. Unknown sizes count as the whole pool.
func (p *poolSwapper) size(id string) float64 {
	if p.onCPU[id] || p.cpuOnly[id] {
		return 0
	}
	if s := p.sizes[id]; s > 0 {
		return s
	}
	return max(p.budget, 0) + 1
}

// rank sorts candidates so the first is the best one to evict.
func (p *poolSwapper) rank(ids []string) {
	now := p.now()
	tier := func(id string) int {
		switch {
		case p.inUse(id):
			return 3 // kept by a rule: only when nothing else makes room
		case p.busy[id] > 0:
			return 2
		case now.Sub(p.lastUsed[id]) < p.protect:
			return 1
		default:
			return 0
		}
	}
	// keep is what we lose by evicting: reload time, discounted by how long
	// the model has sat idle. Lower is cheaper to evict.
	keep := func(id string) float64 {
		idleMin := now.Sub(p.lastUsed[id]).Minutes()
		return p.reloadCost(id).Seconds() / (1 + idleMin)
	}
	sort.SliceStable(ids, func(i, j int) bool {
		ti, tj := tier(ids[i]), tier(ids[j])
		if ti != tj {
			return ti < tj
		}
		ki, kj := keep(ids[i]), keep(ids[j])
		if ki != kj {
			return ki < kj
		}
		return ids[i] < ids[j]
	})
}

// reloadCost is the measured load time, or an estimate of one second per GiB
// until the model has been loaded once.
func (p *poolSwapper) reloadCost(id string) time.Duration {
	if d, ok := p.loadTime[id]; ok {
		return d
	}
	return time.Duration(p.size(id) * float64(time.Second))
}

// OnSwapStart commits the decision: it records which cards target will run on,
// so process launch can read it, and logs the plan.
func (p *poolSwapper) OnSwapStart(target string, running []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cpuOnly[target] {
		delete(p.placed, target)
		p.logger.Infof("pool: loading %s on the CPU (its command keeps it off the GPUs) next to %v", target, running)
		return
	}
	delete(p.onCPU, target) // a new run: GPU if it fits
	if why := p.offlineWhy(target); why != "" {
		delete(p.placed, target)
		delete(p.shares, target)
		p.logger.Warnf("pool: %s", why) // the launch guard refuses the start
		return
	}
	if p.loadingSince == nil {
		p.loadingSince = map[string]time.Time{}
	}
	p.loadingSince[target] = p.now()
	evict := p.evictionForLocked(target, running)
	var staying []string
	for _, id := range running {
		if id != target && !slices.Contains(evict, id) {
			staying = append(staying, id)
		}
	}
	for id := range p.onCPU {
		if !slices.Contains(running, id) {
			delete(p.onCPU, id) // stopped since
		}
	}
	if p.fallsToCPU(target) {
		if ok, _ := p.fits(target, staying); !ok {
			p.onCPU[target] = true
			delete(p.placed, target)
			p.logger.Infof("pool: loading %s on the CPU: its %.1f GiB do not fit beside %v, and it is set to fall back to the CPU rather than unload them",
				target, p.sizes[target], staying)
			return
		}
	}

	used := 0.0
	for _, id := range staying {
		used += p.size(id)
	}

	var cardNote string
	if len(p.cards) > 0 {
		ok, cards := p.fits(target, staying)
		if !ok {
			cards = p.tryAnywayCards(target)
		}
		p.placed[target] = cards
		delete(p.shares, target)
		if all := p.allCards(); ok && len(p.splitCards(target, all)) > 0 {
			free, _ := p.roomBeside(staying, all)
			if p.shares == nil {
				p.shares = map[string]map[string]float64{}
			}
			p.shares[target] = splitShares(all, cards, p.sizes[target], free)
		}
		// Forget models that are gone or about to be stopped for this swap.
		for id := range p.placed {
			if id != target && (!slices.Contains(running, id) || slices.Contains(evict, id)) {
				delete(p.placed, id)
				delete(p.shares, id)
			}
		}
		cardNote = " on GPU " + strings.Join(cards, ",")
		if _, split := p.shares[target]; split {
			cardNote = " split across PCs (RPC) on GPU " + strings.Join(cards, ",")
		} else if p.onNode(target) {
			n, _ := nodes.SplitCard(cards[0])
			cardNote = " on node " + n + " GPU " + strings.Join(cards, ",")
		}
	}

	if len(evict) == 0 {
		p.logger.Infof("pool: loading %s (%.1f GiB)%s next to %v, %.1f/%.1f GiB in use",
			target, p.size(target), cardNote, running, used, p.budget)
		return
	}
	p.logger.Infof("pool: loading %s (%.1f GiB)%s needs room, evicting %v, %.1f/%.1f GiB in use",
		target, p.size(target), cardNote, evict, used, p.budget)
}

// OnServeStart implements scheduler.UsageObserver.
func (p *poolSwapper) OnServeStart(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.busy[id]++
	p.lastUsed[id] = p.now()
}

// StaysLoaded implements scheduler.StaysLoaded: a model used a moment ago
// stays for its next prompt instead of being unloaded for another model, when
// protectWaits is on. The moment is protectWait after its last prompt (the
// gap a chat or agent leaves between prompts), within the protect window.
// Persistent models never get here (they are not evicted at all).
func (p *poolSwapper) StaysLoaded(id string) (bool, float64) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if !p.auto.on && (!p.protectWaits || p.protect <= 0) {
		return false, 0
	}
	t, ok := p.lastUsed[id]
	if !ok {
		return false, 0
	}
	window := p.protect
	if p.protectWait > 0 && p.protectWait < window {
		window = p.protectWait
	}
	if p.auto.on {
		window = p.quiet(id)
	}
	left := window - p.now().Sub(t)
	if left <= 0 {
		return false, 0
	}
	return true, left.Seconds()
}

// MaxWait implements scheduler.WaitLimit: a request that has waited this long
// is no longer held by StaysLoaded.
func (p *poolSwapper) MaxWait() time.Duration {
	p.mu.RLock()
	defer p.mu.RUnlock()
	limit := p.maxWait
	if p.auto.on && limit > 0 {
		// never shorter than a quiet model's own idle time, or it would be cut off
		limit = max(limit, p.auto.idle)
		for id := range p.loadTime {
			limit = max(limit, p.quiet(id))
		}
	}
	return limit
}

// OnServeDone implements scheduler.UsageObserver.
func (p *poolSwapper) OnServeDone(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.busy[id]--; p.busy[id] <= 0 {
		delete(p.busy, id)
	}
	p.lastUsed[id] = p.now()
}

// OnSwapDone implements scheduler.UsageObserver.
func (p *poolSwapper) OnSwapDone(id string, took time.Duration, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := p.machineOf(id)
	if err != nil {
		p.loadFailed(id, m, err)
		return
	}
	delete(p.failedOn[id], m)
	p.loadTime[id] = took
	p.lastUsed[id] = p.now()
}

// modelVRAMGiB is the configured vram, or an estimate from the model file:
// weights plus 20% and 1 GiB for KV cache and buffers. 0 means unknown.
func modelVRAMGiB(mc config.ModelConfig) float64 {
	if mc.VRAM > 0 {
		return mc.VRAM
	}
	argv, err := mc.SanitizedCommand()
	if err != nil {
		return 0
	}
	bytes := modelFileBytes(argv)
	if bytes == 0 {
		return 0
	}
	return float64(bytes)/(1<<30)*1.2 + 1
}

// shardPattern matches the first-shard naming of a split GGUF,
// e.g. model-00001-of-00003.gguf.
var shardPattern = regexp.MustCompile(`^(.*)-(\d{5})-of-(\d{5})\.gguf$`)

// modelFileBytes returns the size of the -m / --model file in argv, summing
// every shard of a split GGUF. 0 means no model file was found.
func modelFileBytes(argv []string) int64 {
	path := ""
	for i, t := range argv {
		if (t == "-m" || t == "--model") && i+1 < len(argv) {
			path = argv[i+1]
			break
		}
		if v, ok := strings.CutPrefix(t, "--model="); ok {
			path = v
			break
		}
	}
	if path == "" {
		return 0
	}

	m := shardPattern.FindStringSubmatch(filepath.Base(path))
	if m == nil {
		fi, err := os.Stat(path)
		if err != nil {
			return 0
		}
		return fi.Size()
	}
	count, _ := strconv.Atoi(m[3])
	var total int64
	for i := 1; i <= count; i++ {
		shard := filepath.Join(filepath.Dir(path), fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[3]))
		fi, err := os.Stat(shard)
		if err != nil {
			return 0
		}
		total += fi.Size()
	}
	return total
}

// drmSysfsRoot is where detectVRAMGiB looks for GPUs.
const drmSysfsRoot = "/sys/class/drm"

var drmCardPattern = regexp.MustCompile(`^card\d+$`)

// detectVRAMGiB sums mem_info_vram_total over every DRM card that reports it
// (AMD cards do, including MI50 / gfx906). 0 means nothing was found.
func detectVRAMGiB(root string) float64 {
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	var total int64
	for _, e := range entries {
		if !drmCardPattern.MatchString(e.Name()) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, e.Name(), "device", "mem_info_vram_total"))
		if err != nil {
			continue
		}
		v, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
		if err != nil || v <= 0 {
			continue
		}
		total += v
	}
	return float64(total) / (1 << 30)
}

// Homeward lists the running models that should go back to node: node is
// the first machine in their list, it has their file, and they run somewhere
// else now (they were started there while node was off or gone). Only idle,
// non-persistent models are listed, so unloading them interrupts no one; the
// next request loads them on node again and frees the room they held here.
func (r *Pool) Homeward(node string, running []string) []string {
	return r.swapper.homeward(node, running)
}

func (p *poolSwapper) homeward(node string, running []string) []string {
	if p.nodes == nil || node == "" || node == nodes.Local {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []string
	for _, id := range running {
		if p.persistent[id] || p.busy[id] > 0 || p.inUse(id) || p.cpuOnly[id] || p.isAuto(id) {
			continue // an "auto" model has no home: Argos chose where it runs
		}
		cards := p.placed[id]
		if len(cards) == 0 {
			continue
		}
		if n, _ := nodes.SplitCard(cards[0]); n == node {
			continue // already there
		}
		ms := p.machinesFor(id)
		if len(ms) == 0 || ms[0] != node || p.sizeOn(id, node) <= 0 {
			continue
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}

// loadFailed remembers that id failed to load on machine m, and whether a
// request waiting for it can try another machine (RetryElsewhere). A split
// model, or a load Argos cancelled itself, is not retried elsewhere.
func (p *poolSwapper) loadFailed(id, m string, err error) {
	if p.nodes == nil || errors.Is(err, context.Canceled) || len(p.shares[id]) > 0 {
		return
	}
	if p.failedOn == nil {
		p.failedOn = map[string]map[string]time.Time{}
	}
	if p.failedOn[id] == nil {
		p.failedOn[id] = map[string]time.Time{}
	}
	p.failedOn[id][m] = p.now()
	all := p.machinesForAll(id)
	left := p.skipFailed(id, all)
	if p.isAuto(id) {
		// Argos chose the PCs: try next only those whose cards can hold it at all
		left = slices.DeleteFunc(left, func(x string) bool { return x != m && !p.canHold(id, x) })
		if len(left) == 0 || (len(left) == 1 && left[0] == m) {
			return
		}
	}
	if len(all) > 1 && !slices.Contains(left, m) {
		if p.retry == nil {
			p.retry = map[string]bool{}
		}
		p.retry[id] = true
		p.logger.Warnf("pool: %s failed to load on %s (%v); its requests try %s next", id, machineLabel(m), err, strings.Join(left, ", "))
	}
}

// RetryElsewhere implements scheduler.Retrier: true once after a failed load
// when the model has another machine to try.
func (p *poolSwapper) RetryElsewhere(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	ok := p.retry[id]
	delete(p.retry, id)
	return ok
}

func machineLabel(m string) string {
	if m == nodes.Local {
		return "this machine"
	}
	return m
}

// canHold reports whether machine m's cards together have room for target
// with nothing else loaded: an "auto" model is never sent to a PC that is
// too small for it, even to retry after a failed load. Called with p.mu held.
func (p *poolSwapper) canHold(target, m string) bool {
	need := p.sizes[target]
	if m != nodes.Local {
		need = p.sizeOn(target, m)
	}
	if need <= 0 {
		return true // unknown size: not this check's call
	}
	total := 0.0
	if m == nodes.Local {
		for _, c := range p.allowedCards(target) {
			total += c.cap
		}
	} else {
		for _, c := range p.allCards() {
			if c.node == m {
				total += c.cap
			}
		}
	}
	return total+1e-9 >= need
}
