package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wizard815/Argos/internal/nodes"
)

// Other programs on this node's cards: what else uses the VRAM and compute,
// so Argos can say "unmanic: ffmpeg x4, 1.3 GiB" instead of nothing. Argos's
// own model servers are left out (the pool already lists them).
//
// It needs the host's process list (pid: host in the node's compose file);
// in its own namespace a container sees none of the other programs. The
// container behind each program is named from the host's docker folder
// mounted read-only at ARGOS_NODE_DOCKER_DIR (default /host-docker): only each
// container's config.v2.json "Name" is read. Without it the short id shows.
// NVIDIA cards only for now: nvidia-smi lists each program on a card.

var (
	procMu   sync.Mutex
	procAt   time.Time
	procLast map[string][]nodes.GPUProc

	containerID = regexp.MustCompile(`[0-9a-f]{64}`)
	argosServer = regexp.MustCompile(`^(llama-(server|bench)|rpc-server|crispasr|whisper-server|sd-server)$`)
)

// procRoot and dockerDir are vars for tests.
var (
	procRoot  = "/proc"
	dockerDir = envOr("ARGOS_NODE_DOCKER_DIR", "/host-docker")
)

func envOr(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// cardProcs is the other programs on each card, keyed by the card id
// CUDA_VISIBLE_DEVICES takes, cached for 10 seconds like cardStats.
func cardProcs() map[string][]nodes.GPUProc {
	procMu.Lock()
	defer procMu.Unlock()
	if time.Since(procAt) < 10*time.Second {
		return procLast
	}
	procAt = time.Now()
	procLast = nil
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ids, err := exec.CommandContext(ctx, "nvidia-smi", "--query-gpu=index,uuid", "--format=csv,noheader").Output()
	if err != nil {
		return nil
	}
	apps, err := exec.CommandContext(ctx, "nvidia-smi", "--query-compute-apps=pid,process_name,used_memory,gpu_uuid",
		"--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	procLast = parseNvidiaProcs(string(ids), string(apps), describeProc)
	return procLast
}

// describeProc names a host process: its program and the container it runs in.
func describeProc(pid int, smiName string) (name, container string) {
	name = filepath.Base(strings.TrimSpace(smiName))
	if b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "comm")); err == nil && strings.TrimSpace(string(b)) != "" {
		name = strings.TrimSpace(string(b))
	}
	if b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "cgroup")); err == nil {
		if id := containerID.FindString(string(b)); id != "" {
			container = containerName(id)
		}
	}
	return name, container
}

var (
	nameMu    sync.Mutex
	nameCache = map[string]string{}
)

// containerName is a container's name from the docker folder, or its short id.
func containerName(id string) string {
	nameMu.Lock()
	defer nameMu.Unlock()
	if n, ok := nameCache[id]; ok {
		return n
	}
	n := id[:12]
	if b, err := os.ReadFile(filepath.Join(dockerDir, id, "config.v2.json")); err == nil {
		var c struct{ Name string }
		if json.Unmarshal(b, &c) == nil && strings.TrimPrefix(c.Name, "/") != "" {
			n = strings.TrimPrefix(c.Name, "/")
		}
	}
	nameCache[id] = n
	return n
}

// parseNvidiaProcs reads `nvidia-smi --query-gpu=index,uuid` and
// `--query-compute-apps=pid,process_name,used_memory,gpu_uuid` into the other
// programs on each card, one entry per program and container with a count.
func parseNvidiaProcs(ids, apps string, describe func(pid int, name string) (string, string)) map[string][]nodes.GPUProc {
	card := map[string]string{}
	for _, line := range strings.Split(ids, "\n") {
		f := strings.Split(line, ",")
		if len(f) == 2 {
			card[strings.TrimSpace(f[1])] = strings.TrimSpace(f[0])
		}
	}
	type key struct{ card, name, container string }
	sum := map[key]*nodes.GPUProc{}
	for _, line := range strings.Split(apps, "\n") {
		f := strings.Split(line, ",")
		if len(f) != 4 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimSpace(f[0]))
		id, ok := card[strings.TrimSpace(f[3])]
		if err != nil || !ok {
			continue
		}
		name, container := describe(pid, f[1])
		if argosServer.MatchString(name) {
			continue
		}
		mib, _ := strconv.ParseFloat(strings.TrimSpace(f[2]), 64) // "[N/A]" on some cards: 0
		k := key{id, name, container}
		if sum[k] == nil {
			sum[k] = &nodes.GPUProc{Name: name, Container: container}
		}
		sum[k].Count++
		sum[k].UsedGiB += mib / 1024
	}
	out := map[string][]nodes.GPUProc{}
	for k, p := range sum {
		p.UsedGiB = float64(int(p.UsedGiB*100+0.5)) / 100
		out[k.card] = append(out[k.card], *p)
	}
	for _, ps := range out {
		sort.Slice(ps, func(i, j int) bool {
			if ps[i].UsedGiB != ps[j].UsedGiB {
				return ps[i].UsedGiB > ps[j].UsedGiB
			}
			return ps[i].Name < ps[j].Name
		})
	}
	return out
}
