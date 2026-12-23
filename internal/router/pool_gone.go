package router

import (
	"context"
	"slices"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
)

// A node that stops answering (network gone, PC asleep) leaves the pool
// after nodes.OfflineAfter, but a model already running there kept its place:
// its requests went to a node that never answered and hung until the caller
// gave up. Found in the hive lab (Bonsai 1.7B on the backup PC, the PC frozen
// for 40 s: a 4-minute hang). The pool now stops such models, so the next
// request starts them on another machine in their list.

const goneEvery = 5 * time.Second

// stranded lists the running models that use a GPU the pool may no longer
// use: on a node that is gone or switched off, or on anything taken offline.
func (p *poolSwapper) stranded(running []string) []string {
	if p.nodes == nil {
		return nil
	}
	usable := map[string]bool{}
	for _, n := range p.nodes.Online() {
		usable[n.Name] = true
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []string
	for _, id := range running {
		if p.usesOffline(id) {
			out = append(out, id)
			continue
		}
		// any card: a model split across PCs loses its layers on a node
		// that goes, though its first card is here
		for _, c := range p.placed[id] {
			if n, _ := nodes.SplitCard(c); n != "" && !usable[n] {
				out = append(out, id)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

func (r *Pool) watchGone(ctx context.Context) {
	if r.swapper.nodes == nil {
		return
	}
	t := time.NewTicker(goneEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		var running []string
		for id := range r.RunningModels() {
			running = append(running, id)
		}
		if ids := r.swapper.stranded(running); len(ids) > 0 {
			r.swapper.logger.Warnf("nodes: stopping %v: the GPU they run on is offline or its node stopped answering; their next request starts them elsewhere", ids)
			r.Unload(0, ids...)
		}
	}
}
