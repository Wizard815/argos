//go:build !windows && !darwin

package perf

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Wizard815/Argos/internal/logmon"
)

// A slow reader still gets every card, not only the first line of each round.
func TestPerf_NvidiaSmiKeepsEveryCard(t *testing.T) {
	d := t.TempDir()
	sh := "#!/bin/bash\nprintf '0, A, u0, 50, 10, 1, 100, 0, 10\\n1, B, u1, 50, 10, 1, 100, 0, 10\\n2, C, u2, 50, 10, 1, 100, 0, 10\\n'\n"
	if err := os.WriteFile(filepath.Join(d, "nvidia-smi"), []byte(sh), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", d+":"+os.Getenv("PATH"))
	ch, err := tryNvidiaSmi(context.Background(), time.Second, logmon.NewWriter(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	seen := map[int]bool{}
	for s := range ch {
		seen[s[0].ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("cards seen: %v", seen)
	}
}
