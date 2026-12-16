package scenarios

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// fileVersion is the format of the scenarios file this Berth writes.
const fileVersion = 1

// ErrNotFound means no scenario has the given ID.
var ErrNotFound = errors.New("scenario not found")

type file struct {
	Version   int        `json:"version"`
	Scenarios []Scenario `json:"scenarios"`
}

// DefaultPath is where scenarios live: berth/scenarios.json in the user's
// config folder (~/.config on Linux). They are personal, so never in the
// project's own files.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}
	return filepath.Join(dir, "berth", "scenarios.json"), nil
}

// Store keeps scenarios in one JSON file. It reads the file on first use
// and writes it whole on every change, through a temporary file and a
// rename, so a crash never leaves half a file. A file it cannot read stays
// untouched, and every call returns the error until it is fixed.
type Store struct {
	path string

	mu     sync.Mutex
	loaded bool
	items  []Scenario
	newID  func() string
}

// NewStore returns a Store over the file at path. An empty path, when the
// config folder is unknown, makes every call fail.
func NewStore(path string) *Store {
	return &Store{path: path, newID: randomID}
}

func randomID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// List returns every scenario, by project and then by name.
func (s *Store) List() ([]Scenario, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, err
	}
	out := slices.Clone(s.items)
	slices.SortFunc(out, func(a, b Scenario) int {
		return cmp.Or(
			cmp.Compare(a.Project.Name, b.Project.Name),
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out, nil
}

// Get returns the scenario with the given ID.
func (s *Store) Get(id string) (Scenario, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return Scenario{}, err
	}
	i := s.index(id)
	if i < 0 {
		return Scenario{}, ErrNotFound
	}
	sc := s.items[i]
	sc.Services = slices.Clone(sc.Services)
	return sc, nil
}

// Save adds sc when its ID is empty, giving it one, or replaces the
// scenario with its ID. It returns the scenario as stored.
func (s *Store) Save(sc Scenario) (Scenario, error) {
	if err := sc.normalize(); err != nil {
		return Scenario{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return Scenario{}, err
	}
	items := slices.Clone(s.items)
	i := -1
	if sc.ID == "" {
		sc.ID = s.newID()
	} else if i = s.index(sc.ID); i < 0 {
		return Scenario{}, ErrNotFound
	}
	for _, other := range items {
		if err := sc.conflicts(other); err != nil {
			return Scenario{}, err
		}
	}
	if i < 0 {
		items = append(items, sc)
	} else {
		items[i] = sc
	}
	if err := s.write(items); err != nil {
		return Scenario{}, err
	}
	s.items = items
	return sc, nil
}

// Delete removes the scenario with the given ID.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	i := s.index(id)
	if i < 0 {
		return ErrNotFound
	}
	items := slices.Delete(slices.Clone(s.items), i, i+1)
	if err := s.write(items); err != nil {
		return err
	}
	s.items = items
	return nil
}

func (s *Store) index(id string) int {
	return slices.IndexFunc(s.items, func(sc Scenario) bool { return sc.ID == id })
}

// load reads the file once. A missing file is an empty store; a failure is
// not remembered, so a file fixed by hand is read on the next call.
func (s *Store) load() error {
	if s.loaded {
		return nil
	}
	if s.path == "" {
		return errors.New("scenarios cannot be stored: the config folder is unknown")
	}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		s.items, s.loaded = nil, true
		return nil
	}
	if err != nil {
		return fmt.Errorf("read scenarios: %w", err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("scenarios file %s is damaged (%v): fix or remove it", s.path, err)
	}
	if f.Version > fileVersion {
		return fmt.Errorf("scenarios file %s is from a newer Berth (version %d): update Berth", s.path, f.Version)
	}
	s.items, s.loaded = f.Scenarios, true
	return nil
}

func (s *Store) write(items []Scenario) error {
	if items == nil {
		items = []Scenario{}
	}
	data, err := json.MarshalIndent(file{Version: fileVersion, Scenarios: items}, "", "  ")
	if err != nil {
		return fmt.Errorf("save scenarios: %w", err)
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save scenarios: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".scenarios-*.json")
	if err != nil {
		return fmt.Errorf("save scenarios: %w", err)
	}
	// CreateTemp makes the file 0600; the rename keeps that mode.
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("save scenarios: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("save scenarios: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("save scenarios: %w", err)
	}
	if err := os.Rename(tmp.Name(), s.path); err != nil {
		return fmt.Errorf("save scenarios: %w", err)
	}
	return nil
}
