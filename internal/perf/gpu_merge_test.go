package perf

import (
	"context"
	"testing"
	"time"
)

func TestCombineGpuStats_NvidiaAfterAmd(t *testing.T) {
	amd := []GpuStat{{ID: 0, Name: "MI50"}, {ID: 1, Name: "MI50"}}
	nv := map[int]GpuStat{0: {ID: 0, Name: "Tesla P4"}}
	got := combineGpuStats(amd, nv, 2)
	if len(got) != 3 || got[0].ID != 0 || got[1].ID != 1 || got[2].ID != 2 || got[2].Name != "Tesla P4" {
		t.Fatalf("got %+v", got)
	}
	if nv[0].ID != 0 {
		t.Fatal("the NVIDIA map must not be changed")
	}
}

func TestCombineGpuStats_NvidiaKeepsItsNumberBeforeAmdReports(t *testing.T) {
	got := combineGpuStats(nil, map[int]GpuStat{0: {ID: 0, Name: "Tesla P4"}}, 2)
	if len(got) != 1 || got[0].ID != 2 {
		t.Fatalf("the P4 must be GPU 2 from the first reading, got %+v", got)
	}
}

func TestMergeGpuStreams(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	amd, nv := make(chan []GpuStat, 1), make(chan []GpuStat, 1)
	out := mergeGpuStreams(ctx, amd, nv, 2)
	next := func() []GpuStat {
		select {
		case s := <-out:
			return s
		case <-time.After(2 * time.Second):
			t.Fatal("no merged update")
			return nil
		}
	}
	amd <- []GpuStat{{ID: 0}, {ID: 1}}
	if s := next(); len(s) != 2 {
		t.Fatalf("AMD only: %+v", s)
	}
	nv <- []GpuStat{{ID: 0, Name: "Tesla P4"}}
	if s := next(); len(s) != 3 || s[2].ID != 2 {
		t.Fatalf("both: %+v", s)
	}
	close(nv)
	amd <- []GpuStat{{ID: 0}, {ID: 1}}
	if s := next(); len(s) != 2 {
		t.Fatalf("NVIDIA gone, AMD keeps going: %+v", s)
	}
	close(amd)
	select {
	case _, ok := <-out:
		if ok {
			t.Fatal("expected the merged channel to close")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("merged channel did not close")
	}
}
