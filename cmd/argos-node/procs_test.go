package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Wizard815/Argos/internal/nodes"
	"github.com/stretchr/testify/assert"
)

func TestNodeProcs_OtherProgramsOnEachCardAreNamed(t *testing.T) {
	ids := "0, GPU-aaa\n1, GPU-bbb\n"
	apps := "100, /usr/bin/ffmpeg, 377, GPU-aaa\n101, ffmpeg, 145, GPU-aaa\n200, /app/llama-server, 4000, GPU-aaa\n" +
		"300, Plex Transcoder, 512, GPU-bbb\n400, ghost, 10, GPU-zzz\nbad line\n"
	who := map[int][2]string{100: {"ffmpeg", "unmanic"}, 101: {"ffmpeg", "unmanic"}, 200: {"llama-server", "llama-cuda"}, 300: {"Plex Transcoder", "plex"}}
	got := parseNvidiaProcs(ids, apps, func(pid int, _ string) (string, string) { return who[pid][0], who[pid][1] })
	assert.Equal(t, []nodes.GPUProc{{Name: "ffmpeg", Container: "unmanic", Count: 2, UsedGiB: 0.51}}, got["0"], "Argos's own llama-server is left out")
	assert.Equal(t, []nodes.GPUProc{{Name: "Plex Transcoder", Container: "plex", Count: 1, UsedGiB: 0.5}}, got["1"])
	assert.Len(t, got, 2, "a card this node does not have is skipped")
}

func TestNodeProcs_ContainerNamedFromTheDockerFolder(t *testing.T) {
	dir := t.TempDir()
	procRoot, dockerDir = filepath.Join(dir, "proc"), filepath.Join(dir, "docker")
	t.Cleanup(func() { procRoot, dockerDir = "/proc", "/host-docker" })
	id := "06d7ea2bb2a60339d888b701ed0e6f1f0b7a1c2d3e4f5a6b7c8d9e0f1a2b3c4d"
	other := "11111111111111111111111111111111111111111111111111111111111111aa"
	os.MkdirAll(filepath.Join(procRoot, "7"), 0o755)
	os.WriteFile(filepath.Join(procRoot, "7", "comm"), []byte("ffmpeg\n"), 0o644)
	os.WriteFile(filepath.Join(procRoot, "7", "cgroup"), []byte("0::/docker/"+id+"\n"), 0o644)
	os.MkdirAll(filepath.Join(procRoot, "8"), 0o755)
	os.WriteFile(filepath.Join(procRoot, "8", "cgroup"), []byte("0::/system.slice/docker-"+other+".scope\n"), 0o644)
	os.MkdirAll(filepath.Join(dockerDir, id), 0o755)
	os.WriteFile(filepath.Join(dockerDir, id, "config.v2.json"), []byte(`{"Name":"/unmanic","Config":{}}`), 0o644)

	name, c := describeProc(7, "/usr/bin/ffmpeg")
	assert.Equal(t, [2]string{"ffmpeg", "unmanic"}, [2]string{name, c})
	name, c = describeProc(8, "/usr/lib/plexmediaserver/Plex Transcoder")
	assert.Equal(t, [2]string{"Plex Transcoder", "111111111111"}, [2]string{name, c}, "no comm: nvidia-smi's name; no docker folder: the short id")
	name, c = describeProc(9, "python3")
	assert.Equal(t, [2]string{"python3", ""}, [2]string{name, c}, "a program outside any container")
}
