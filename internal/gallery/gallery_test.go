package gallery

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestGallery_TitleFromPrompt(t *testing.T) {
	cases := map[string]string{
		"a dwarf cleric holding a lantern, fantasy illustration": "Dwarf cleric holding a lantern",
		"The red soldier": "Red soldier",
		"an elf":          "Elf",
		"":                "",
		"knight with a red cape and a very long sword made of glass": "Knight with a red cape and a very long",
	}
	for in, want := range cases {
		if got := TitleFrom(in); got != want {
			t.Errorf("TitleFrom(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGallery_RenameAndOldEntriesGetANameToo(t *testing.T) {
	s := New(t.TempDir())
	e := &Entry{Kind: "image", Model: "img-pixel", Prompt: "a dwarf, pixel art", Mime: "image/png", Batch: "b"}
	if err := s.Save(e, []byte("png"), nil); err != nil {
		t.Fatal(err)
	}
	if e.Title != "Dwarf" {
		t.Fatalf("title = %q", e.Title)
	}
	name := "Bob the dwarf"
	got, err := s.Rate(e.ID, nil, nil, &name)
	if err != nil || got.Title != name {
		t.Fatalf("rename: %v %q", err, got.Title)
	}
	bad := "two\nlines"
	if _, err := s.Rate(e.ID, nil, nil, &bad); err == nil {
		t.Fatal("a two-line name was accepted")
	}
	empty := ""
	got, _ = s.Rate(e.ID, nil, nil, &empty)
	if got.Title != "Dwarf" {
		t.Fatalf("clearing the name should fall back to the prompt: %q", got.Title)
	}
	list, _, _ := s.List(Filter{})
	if len(list) != 1 || !strings.HasPrefix(list[0].Title, "Dwarf") {
		t.Fatalf("list = %+v", list)
	}
}

func TestGallery_PruneKeepsRecordDropsFile(t *testing.T) {
	s := New(t.TempDir())
	old := time.Now().Add(-10 * 24 * time.Hour)
	var ids []string
	for _, stars := range []int{0, 1, 2, 3} {
		e := &Entry{Kind: "image", Model: "img-pixel", Prompt: "x", Mime: "image/png", Created: old}
		if err := s.Save(e, []byte("png"), nil); err != nil {
			t.Fatal(err)
		}
		st := stars
		s.Rate(e.ID, &st, nil, nil)
		ids = append(ids, e.ID)
	}
	if n, _ := s.Prune(2, 30*24*time.Hour, time.Now(), false); n != 0 {
		t.Fatalf("too young to prune, got %d", n)
	}
	if n, _ := s.Prune(2, 7*24*time.Hour, time.Now(), true); n != 2 {
		t.Fatalf("dry run = %d", n)
	}
	if n, _ := s.Prune(2, 7*24*time.Hour, time.Now(), false); n != 2 {
		t.Fatalf("pruned = %d", n)
	}
	_, total, _ := s.List(Filter{})
	if total != 2 {
		t.Fatalf("shown = %d, want the unrated and 3-star ones", total)
	}
	e, ok := New(s.Dir()).Get(ids[1])
	if !ok || !e.Pruned {
		t.Fatalf("record kept and marked: %v %v", e, ok)
	}
	if _, err := os.Stat(s.Path(e.File)); !os.IsNotExist(err) {
		t.Fatalf("file should be gone: %v", err)
	}
}

func TestGallery_SettingsAreChecked(t *testing.T) {
	s := New(t.TempDir())
	if err := s.SaveSettings(Settings{CleanupStars: 5}); err == nil {
		t.Fatal("5 stars should be refused")
	}
	if err := s.SaveSettings(Settings{CleanupStars: 2, CleanupDays: 7}); err != nil {
		t.Fatal(err)
	}
	if st := New(s.Dir()).LoadSettings(); st.CleanupStars != 2 || st.CleanupDays != 7 {
		t.Fatalf("settings = %v", st)
	}
}
