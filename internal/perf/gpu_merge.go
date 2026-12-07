package perf

import (
	"context"
	"sort"
)

// A machine with AMD and NVIDIA cards (MI50s next to a Tesla P4, say) used to show only one vendor: the first
// tool found won, and nvidia-smi is tried before rocm-smi. mergeGpuStreams reads both and sends one list.
//
// AMD cards keep their own numbers (0, 1, ...): they match HIP_VISIBLE_DEVICES and the kernel's card order,
// which the builder's sysfs sensors use too. NVIDIA cards are numbered after them, so on two MI50s and a P4
// the P4 is GPU 2. amdCount is known up front (the kernel's card list), so the P4 does not start out as GPU 0
// and then move while the first AMD reading is still on its way.

// combineGpuStats is one merged list: the AMD cards as read, then the NVIDIA cards renumbered from amdCount.
func combineGpuStats(amd []GpuStat, nv map[int]GpuStat, amdCount int) []GpuStat {
	offset := amdCount
	for _, g := range amd {
		if g.ID+1 > offset {
			offset = g.ID + 1
		}
	}
	out := make([]GpuStat, 0, len(amd)+len(nv))
	out = append(out, amd...)
	ids := make([]int, 0, len(nv))
	for id := range nv {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		g := nv[id]
		g.ID = offset + id
		out = append(out, g)
	}
	return out
}

// mergeGpuStreams forwards every update of either stream as the combined list. nvidia-smi --loop sends one
// card per line, so the NVIDIA side is kept per card. When one stream ends its cards are dropped and the
// other keeps going; the merged channel closes when both have ended.
func mergeGpuStreams(ctx context.Context, amdCh, nvCh chan []GpuStat, amdCount int) chan []GpuStat {
	out := make(chan []GpuStat, 1)
	go func() {
		defer close(out)
		var amd []GpuStat
		nv := map[int]GpuStat{}
		send := func() {
			merged := combineGpuStats(amd, nv, amdCount)
			if len(merged) == 0 {
				return
			}
			select {
			case out <- merged:
			default:
				// the reader is behind: replace the unread list with this newer one
				select {
				case <-out:
				default:
				}
				select {
				case out <- merged:
				default:
				}
			}
		}
		for amdCh != nil || nvCh != nil {
			select {
			case <-ctx.Done():
				return
			case s, ok := <-amdCh:
				if !ok {
					amdCh, amd = nil, nil
					continue
				}
				amd = s
				send()
			case s, ok := <-nvCh:
				if !ok {
					nvCh, nv = nil, map[int]GpuStat{}
					continue
				}
				for _, g := range s {
					nv[g.ID] = g
				}
				send()
			}
		}
	}()
	return out
}
