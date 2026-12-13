package store

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestStore_CreateGetList(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Create("  Goblin ", ".png", []byte("png"))
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Goblin" || !p.Shared {
		t.Errorf("bad project %+v", p)
	}
	if b, _ := os.ReadFile(filepath.Join(s.ProjectDir(p.ID), "drawing.png")); string(b) != "png" {
		t.Errorf("drawing not saved")
	}
	got, err := s.Get(p.ID)
	if err != nil || got.ID != p.ID {
		t.Fatalf("get: %v %v", got, err)
	}
	list, _ := s.List()
	if len(list) != 1 {
		t.Errorf("list: %d", len(list))
	}
}

func TestStore_RejectsBadIDs(t *testing.T) {
	s, _ := Open(t.TempDir())
	for _, id := range []string{"", "../x", "a/b", "A", "x.y", "..", "very-long-id-that-goes-on-and-on-and-on"} {
		if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", id, err)
		}
		if err := s.Delete(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("delete %q: %v", id, err)
		}
	}
}

func TestStore_ConcurrentUpdates(t *testing.T) {
	s, _ := Open(t.TempDir())
	p, _ := s.Create("x", ".png", []byte("x"))
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.Update(p.ID, func(p *Project) error {
				p.Variants = append(p.Variants, Variant{ID: NewID()})
				return nil
			})
		}()
	}
	wg.Wait()
	got, _ := s.Get(p.ID)
	if len(got.Variants) != 20 {
		t.Errorf("lost updates: %d", len(got.Variants))
	}
}

func TestStore_UpdateErrorSavesNothing(t *testing.T) {
	s, _ := Open(t.TempDir())
	p, _ := s.Create("x", ".png", []byte("x"))
	_, err := s.Update(p.ID, func(p *Project) error {
		p.Name = "changed"
		return errors.New("no")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	got, _ := s.Get(p.ID)
	if got.Name != "x" {
		t.Errorf("saved despite error")
	}
}

func TestStore_Delete(t *testing.T) {
	s, _ := Open(t.TempDir())
	p, _ := s.Create("x", ".png", []byte("x"))
	if err := s.Delete(p.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.ProjectDir(p.ID)); !os.IsNotExist(err) {
		t.Errorf("folder still there")
	}
}
