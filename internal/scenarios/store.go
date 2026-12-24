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
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
)

// fileVersion is the format of the scenarios file this Berth writes.
// Version 2 added apps; a version 1 file reads as one without them and is
// written as the current version on the next change, which an older Berth
// then refuses instead of dropping them. Early version 2 files also kept a
// "projects" list of compose projects opened with Open…: it is ignored
// and goes with the next write.
// Version 3 replaced an app's envFile, a flag for the .env next to the
// Dockerfile, with envFilePath (migrateApp). The keys differ so that Berth
// 0.2.1, which decodes the whole file before it checks the version, still
// gets to the check and says the file is newer, instead of calling it
// damaged; written back by 0.2.1, the file would lose the path.
// The "opened" list came later without a new version: Berth 0.2.5 reads
// such a file and drops the list with its next write, and opening the files
// again costs less than scenarios that an older Berth refuses to load.
const fileVersion = 3

// ErrNotFound means no scenario has the given ID.
var ErrNotFound = errors.New("scenario not found")

type file struct {
	Version   int        `json:"version"`
	Scenarios []Scenario `json:"scenarios"`
	Apps      []apps.App `json:"apps"`
	// Opened are the compose projects opened with Open…, one per name.
	Opened []compose.Project `json:"opened"`
}

// DefaultPath is where scenarios, Dockerfile apps and opened projects live:
// berth/scenarios.json in the user's config folder (~/.config on Linux).
// They are personal, so never in the project's own files.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}
	return filepath.Join(dir, "berth", "scenarios.json"), nil
}

// Store keeps scenarios, Dockerfile apps and opened projects in one JSON
// file. Every call reads the file again when its time or size changed, so
// edits made by hand while Berth runs are kept; every change writes it
// whole, through a temporary file and a rename, so a crash never leaves
// half a file. A file it cannot read stays untouched, and every call
// returns the error until it is fixed.
type Store struct {
	path string

	mu     sync.Mutex
	loaded bool
	stamp  stamp
	data   file
	newID  func() string
}

// stamp is what tells a changed file apart: whether it exists, its time
// and its size.
type stamp struct {
	exists bool
	mod    time.Time
	size   int64
}

func (a stamp) same(b stamp) bool {
	return a.exists == b.exists && a.mod.Equal(b.mod) && a.size == b.size
}

func (s *Store) statFile() (stamp, error) {
	fi, err := os.Stat(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return stamp{}, nil
	}
	if err != nil {
		return stamp{}, fmt.Errorf("read scenarios: %w", err)
	}
	return stamp{exists: true, mod: fi.ModTime(), size: fi.Size()}, nil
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
	out := slices.Clone(s.data.Scenarios)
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
	sc := s.data.Scenarios[i]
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
	items := slices.Clone(s.data.Scenarios)
	i := -1
	if sc.ID == "" {
		sc.ID = s.newID()
	} else if i = s.index(sc.ID); i < 0 {
		return Scenario{}, ErrNotFound
	}
	if s.appNamed(sc.Project.Name) {
		return Scenario{}, fmt.Errorf("a Dockerfile app is named %s: rename or remove it first", sc.Project.Name)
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
	f := s.data
	f.Scenarios = items
	if err := s.write(f); err != nil {
		return Scenario{}, err
	}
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
	f := s.data
	f.Scenarios = slices.Delete(slices.Clone(s.data.Scenarios), i, i+1)
	return s.write(f)
}

// DeleteScenarios removes the scenarios ids of project in one write: the
// ones the confirmation listed. It refuses all of them when any is gone or
// belongs to another project, so a stale dialog deletes nothing.
func (s *Store) DeleteScenarios(project string, ids []string) error {
	if project == "" || len(ids) == 0 {
		return errors.New("no scenarios selected")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	drop := make(map[string]bool, len(ids))
	for _, id := range ids {
		i := s.index(id)
		if i < 0 || s.data.Scenarios[i].Project.Name != project {
			return fmt.Errorf("a scenario of %s changed meanwhile: refresh and try again", project)
		}
		drop[id] = true
	}
	f := s.data
	f.Scenarios = slices.DeleteFunc(slices.Clone(s.data.Scenarios), func(sc Scenario) bool { return drop[sc.ID] })
	return s.write(f)
}

func (s *Store) index(id string) int {
	return slices.IndexFunc(s.data.Scenarios, func(sc Scenario) bool { return sc.ID == id })
}

// load reads the file unless it is unchanged since the last read or
// write. A missing file is an empty store. A failure is not remembered, so
// a file fixed by hand is read on the next call.
func (s *Store) load() error {
	if s.path == "" {
		return errors.New("scenarios cannot be stored: the config folder is unknown")
	}
	st, err := s.statFile()
	if err != nil {
		s.loaded = false
		return err
	}
	if s.loaded && st.same(s.stamp) {
		return nil
	}
	s.loaded = false
	if !st.exists {
		s.data, s.stamp, s.loaded = file{}, st, true
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return fmt.Errorf("read scenarios: %w", err)
	}
	f, err := decodeFile(data)
	if err != nil {
		return fmt.Errorf("scenarios file %s is damaged (%v): fix or remove it", s.path, err)
	}
	if f.Version > fileVersion {
		return fmt.Errorf("scenarios file %s is from a newer Berth (version %d): update Berth", s.path, f.Version)
	}
	s.data, s.stamp, s.loaded = f, st, true
	// Both lists, always: || would skip the apps once a scenario was fixed.
	fixedScenarios := fixIDs(s.data.Scenarios, s.newID, func(sc *Scenario) *string { return &sc.ID })
	fixedApps := fixIDs(s.data.Apps, s.newID, func(a *apps.App) *string { return &a.ID })
	if fixedScenarios || fixedApps {
		// Written back at once, so the new IDs survive a reload and a
		// restart. If the write fails they still hold until the file
		// changes; the next Save tries again.
		_ = s.write(s.data)
	}
	return nil
}

// decodeFile reads a scenarios file of any version, its apps through
// migrateApp. The version is checked by the caller.
func decodeFile(data []byte) (file, error) {
	var raw struct {
		Version   int               `json:"version"`
		Scenarios []Scenario        `json:"scenarios"`
		Apps      []json.RawMessage `json:"apps"`
		Opened    []compose.Project `json:"opened"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return file{}, err
	}
	f := file{Version: raw.Version, Scenarios: raw.Scenarios, Opened: raw.Opened}
	if raw.Version > fileVersion {
		return f, nil
	}
	for _, r := range raw.Apps {
		a, err := migrateApp(r)
		if err != nil {
			return file{}, err
		}
		f.Apps = append(f.Apps, a)
	}
	return f, nil
}

// migrateApp reads an app; before version 3, envFile was true to pass the
// .env next to the Dockerfile, and that file becomes its path. The new
// path is written with the next change, and envFile is not written again.
func migrateApp(data json.RawMessage) (apps.App, error) {
	var a apps.App
	if err := json.Unmarshal(data, &a); err != nil {
		return apps.App{}, err
	}
	var old struct {
		EnvFile bool `json:"envFile"`
	}
	// A hand-edited envFile that is not a flag is ignored, as unknown keys are.
	if json.Unmarshal(data, &old) == nil && old.EnvFile && a.EnvFile == "" && a.Dockerfile != "" {
		a.EnvFile = filepath.Join(filepath.Dir(a.Dockerfile), ".env")
	}
	return a, nil
}

// fixIDs gives items of a hand-edited file without an ID, or with one
// another item already has, a new ID, and reports whether it did.
func fixIDs[T any](items []T, newID func() string, id func(*T) *string) bool {
	seen := make(map[string]bool, len(items))
	fixed := false
	for i := range items {
		p := id(&items[i])
		for *p == "" || seen[*p] {
			*p = newID()
			fixed = true
		}
		seen[*p] = true
	}
	return fixed
}

// write writes f whole and makes it the store's state.
func (s *Store) write(f file) error {
	f.Version = fileVersion
	if f.Scenarios == nil {
		f.Scenarios = []Scenario{}
	}
	if f.Apps == nil {
		f.Apps = []apps.App{}
	}
	if f.Opened == nil {
		f.Opened = []compose.Project{}
	}
	data, err := json.MarshalIndent(f, "", "  ")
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
	s.data = f
	st, err := s.statFile()
	if err != nil {
		return err
	}
	s.stamp = st
	return nil
}
