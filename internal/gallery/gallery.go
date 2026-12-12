// Package gallery keeps the pictures and 3D models made on the Images page:
// one file per result plus a small JSON file with how it was made (model,
// prompt, seed, settings) and Wizard's stars. Plain files, so they can be
// opened, backed up or fed to a training run without Argos.
package gallery

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry is one saved result.
type Entry struct {
	ID       string         `json:"id"`
	Created  time.Time      `json:"created"`
	Kind     string         `json:"kind"` // image or mesh
	Model    string         `json:"model"`
	Prompt   string         `json:"prompt"`
	Negative string         `json:"negative,omitempty"`
	Seed     int64          `json:"seed"`
	Size     string         `json:"size,omitempty"`
	Vars     map[string]any `json:"vars,omitempty"`
	// Source is the entry this one was made from (a picture sent to 3D or
	// used as the photo for pixel art).
	Source string `json:"source,omitempty"`
	// Batch groups the results of one request.
	Batch    string `json:"batch"`
	File     string `json:"file"`
	Mime     string `json:"mime"`
	Preview  string `json:"preview,omitempty"`
	Stars    int    `json:"stars"`
	Note     string `json:"note,omitempty"`
	Duration int64  `json:"duration_ms,omitempty"`
}

// Store is a folder of entries.
type Store struct {
	dir     string
	mu      sync.Mutex
	entries map[string]*Entry
	loaded  bool
}

// New returns a store in dir (created on first save).
func New(dir string) *Store { return &Store{dir: dir, entries: map[string]*Entry{}} }

// Dir is the folder the store writes to.
func (s *Store) Dir() string { return s.dir }

var idRe = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{8}$`)

// ValidID reports whether id has the shape NewID makes, so a request can
// never name a path outside the folder.
func ValidID(id string) bool { return idRe.MatchString(id) }

// NewID returns a sortable id: time, then random.
func NewID(t time.Time) string {
	b := make([]byte, 4)
	rand.Read(b)
	return t.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}

func (s *Store) load() error {
	if s.loaded {
		return nil
	}
	files, err := filepath.Glob(filepath.Join(s.dir, "*.json"))
	if err != nil {
		return err
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var e Entry
		if json.Unmarshal(data, &e) != nil || !ValidID(e.ID) {
			continue
		}
		s.entries[e.ID] = &e
	}
	s.loaded = true
	return nil
}

func extFor(mime string) string {
	switch mime {
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "model/gltf-binary":
		return ".glb"
	case "model/stl":
		return ".stl"
	case "model/obj":
		return ".obj"
	}
	if strings.HasPrefix(mime, "image/") {
		return ".png"
	}
	return ".bin"
}

// Save writes the result file, its preview (if any) and the entry. e.ID,
// e.File and e.Preview are filled in.
func (s *Store) Save(e *Entry, data, preview []byte) error {
	if s.dir == "" {
		return errors.New("no gallery folder set")
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("gallery folder %s: %w", s.dir, err)
	}
	if e.Created.IsZero() {
		e.Created = time.Now()
	}
	e.ID = NewID(e.Created)
	e.File = e.ID + extFor(e.Mime)
	if err := os.WriteFile(filepath.Join(s.dir, e.File), data, 0o644); err != nil {
		return err
	}
	if len(preview) > 0 {
		e.Preview = e.ID + "-preview.png"
		if err := os.WriteFile(filepath.Join(s.dir, e.Preview), preview, 0o644); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if err := s.writeEntry(e); err != nil {
		return err
	}
	s.entries[e.ID] = e
	return nil
}

func (s *Store) writeEntry(e *Entry) error {
	data, _ := json.MarshalIndent(e, "", "  ")
	tmp := filepath.Join(s.dir, e.ID+".json.tmp")
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.dir, e.ID+".json"))
}

// Filter narrows a listing.
type Filter struct {
	Kind     string
	Model    string
	MinStars int
	Batch    string
	Limit    int
	Before   string // ids older than this one (paging)
}

// List returns entries, newest first.
func (s *Store) List(f Filter) ([]Entry, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, 0, err
	}
	var all []Entry
	for _, e := range s.entries {
		if (f.Kind != "" && e.Kind != f.Kind) || (f.Model != "" && e.Model != f.Model) ||
			e.Stars < f.MinStars || (f.Batch != "" && e.Batch != f.Batch) ||
			(f.Before != "" && e.ID >= f.Before) {
			continue
		}
		all = append(all, *e)
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID > all[j].ID })
	total := len(all)
	if f.Limit > 0 && len(all) > f.Limit {
		all = all[:f.Limit]
	}
	return all, total, nil
}

// Get returns one entry.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	e, ok := s.entries[id]
	if !ok {
		return Entry{}, false
	}
	return *e, true
}

// Path is the full path of a file of the entry (its File or Preview).
func (s *Store) Path(name string) string { return filepath.Join(s.dir, filepath.Base(name)) }

// Rate sets stars (0 to 5) and the note.
func (s *Store) Rate(id string, stars *int, note *string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	e, ok := s.entries[id]
	if !ok {
		return Entry{}, os.ErrNotExist
	}
	if stars != nil {
		if *stars < 0 || *stars > 5 {
			return Entry{}, errors.New("stars are 0 to 5")
		}
		e.Stars = *stars
	}
	if note != nil {
		if len(*note) > 2000 {
			return Entry{}, errors.New("the note is too long")
		}
		e.Note = *note
	}
	if err := s.writeEntry(e); err != nil {
		return Entry{}, err
	}
	return *e, nil
}

// Delete removes an entry and its files.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	e, ok := s.entries[id]
	if !ok {
		return os.ErrNotExist
	}
	for _, f := range []string{e.File, e.Preview, e.ID + ".json"} {
		if f != "" {
			os.Remove(filepath.Join(s.dir, filepath.Base(f)))
		}
	}
	delete(s.entries, id)
	return nil
}
