// Package store keeps projects, variants and ratings as JSON files under
// the data folder:
//
//	<data>/projects/<id>/project.json
//	<data>/projects/<id>/drawing.<ext>
//	<data>/projects/<id>/v/<variant>/{front.png,back.png,model.glb,info.json}
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Project is one drawing and everything made from it.
type Project struct {
	ID       string             `json:"id"`
	Name     string             `json:"name"`
	Drawing  string             `json:"drawing"` // file name inside the project folder
	Created  time.Time          `json:"created"`
	Locks    map[string]float64 `json:"locks,omitempty"`
	Shared   bool               `json:"shared"` // learn from ratings on other drawings too
	Batches  []Batch            `json:"batches"`
	Variants []Variant          `json:"variants"`
}

// Batch is one Blender run.
type Batch struct {
	N        int       `json:"n"`
	Status   string    `json:"status"` // queued, running, done, failed
	Done     int       `json:"done"`
	Total    int       `json:"total"`
	Note     string    `json:"note,omitempty"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created"`
	Finished time.Time `json:"finished,omitempty"`
}

// Variant is one generated model.
type Variant struct {
	ID     string             `json:"id"`
	Batch  int                `json:"batch"`
	Params map[string]float64 `json:"params"`
	Source string             `json:"source"` // start, taste, anchor, tweak, wild
	Guess  float64            `json:"guess,omitempty"`
	Stars  int                `json:"stars,omitempty"` // 0 = not rated
	Status string             `json:"status"`          // pending, ok, failed
	Error  string             `json:"error,omitempty"`
	Info   *Info              `json:"info,omitempty"`
	Rated  time.Time          `json:"rated,omitempty"`
}

// Info is what Blender reported for a variant.
type Info struct {
	OK        bool        `json:"ok"`
	Error     string      `json:"error,omitempty"`
	Verts     int         `json:"verts"`
	Faces     int         `json:"faces"`
	Bones     int         `json:"bones"`
	Rig       string      `json:"rig"`
	Seconds   float64     `json:"seconds"`
	BoneLines [][]float64 `json:"bone_lines,omitempty"`
}

// ErrNotFound is returned for unknown projects or variants.
var ErrNotFound = errors.New("not found")

// Store is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex
}

// Open creates the folders if needed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "projects"), 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// Dir is the data folder.
func (s *Store) Dir() string { return s.dir }

// ProjectDir is where a project's files live.
func (s *Store) ProjectDir(id string) string {
	return filepath.Join(s.dir, "projects", id)
}

// VariantDir is where a variant's files live.
func (s *Store) VariantDir(pid, vid string) string {
	return filepath.Join(s.ProjectDir(pid), "v", vid)
}

// NewID returns a short random id.
func NewID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// ValidID reports whether id looks like one of ours (no path tricks).
func ValidID(id string) bool {
	if len(id) == 0 || len(id) > 32 {
		return false
	}
	for _, c := range id {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// Create stores a new project with its drawing.
func (s *Store) Create(name, ext string, drawing []byte) (*Project, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Drawing " + time.Now().Format("Jan 2 15:04")
	}
	if len(name) > 80 {
		name = name[:80]
	}
	p := &Project{ID: NewID(), Name: name, Drawing: "drawing" + ext, Created: time.Now().UTC(), Shared: true}
	dir := s.ProjectDir(p.ID)
	if err := os.MkdirAll(filepath.Join(dir, "v"), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, p.Drawing), drawing, 0o644); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return p, s.save(p)
}

// Get loads a project.
func (s *Store) Get(id string) (*Project, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load(id)
}

// List returns every project, newest first.
func (s *Store) List() ([]*Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ents, err := os.ReadDir(filepath.Join(s.dir, "projects"))
	if err != nil {
		return nil, err
	}
	var out []*Project
	for _, e := range ents {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		p, err := s.load(e.Name())
		if err != nil {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Created.After(out[j].Created) })
	return out, nil
}

// Update loads a project, lets fn change it and saves it, all under the lock.
func (s *Store) Update(id string, fn func(p *Project) error) (*Project, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.load(id)
	if err != nil {
		return nil, err
	}
	if err := fn(p); err != nil {
		return nil, err
	}
	return p, s.save(p)
}

// Delete removes a project and its files.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.load(id); err != nil {
		return err
	}
	return os.RemoveAll(s.ProjectDir(id))
}

// Variant finds a variant by id.
func (p *Project) Variant(id string) *Variant {
	for i := range p.Variants {
		if p.Variants[i].ID == id {
			return &p.Variants[i]
		}
	}
	return nil
}

// Batch finds a batch by number.
func (p *Project) Batch(n int) *Batch {
	for i := range p.Batches {
		if p.Batches[i].N == n {
			return &p.Batches[i]
		}
	}
	return nil
}

func (s *Store) load(id string) (*Project, error) {
	b, err := os.ReadFile(filepath.Join(s.ProjectDir(id), "project.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var p Project
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("project %s: %w", id, err)
	}
	return &p, nil
}

func (s *Store) save(p *Project) error {
	b, err := json.MarshalIndent(p, "", " ")
	if err != nil {
		return err
	}
	dir := s.ProjectDir(p.ID)
	tmp, err := os.CreateTemp(dir, ".project-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, "project.json"))
}
