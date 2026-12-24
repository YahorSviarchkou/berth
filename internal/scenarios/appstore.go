package scenarios

import (
	"bytes"
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
)

// Apps returns the Dockerfile apps by name.
func (s *Store) Apps() ([]apps.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, err
	}
	out := make([]apps.App, len(s.data.Apps))
	for i, a := range s.data.Apps {
		out[i] = cloneApp(a)
	}
	slices.SortFunc(out, func(a, b apps.App) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return out, nil
}

// App returns the Dockerfile app with the given ID.
func (s *Store) App(id string) (apps.App, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return apps.App{}, err
	}
	i := s.appIndex(id)
	if i < 0 {
		return apps.App{}, apps.ErrNotFound
	}
	return cloneApp(s.data.Apps[i]), nil
}

// SaveApp adds a when its ID is empty, giving it one, or replaces the app
// with its ID, and returns it as stored. The time and the settings of the
// last build are the store's to keep, whatever a says. Its name must not be
// another app's, the project of a scenario or an opened project's.
func (s *Store) SaveApp(a apps.App) (apps.App, error) {
	if err := a.Normalize(); err != nil {
		return apps.App{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return apps.App{}, err
	}
	i := -1
	if a.ID == "" {
		a.ID = s.newID()
		a.BuiltAt, a.BuildStamp = 0, ""
	} else if i = s.appIndex(a.ID); i < 0 {
		return apps.App{}, apps.ErrNotFound
	} else {
		old := s.data.Apps[i]
		a.BuiltAt, a.BuildStamp = old.BuiltAt, old.BuildStamp
		if old.BuiltAt != 0 && old.BuildStamp == "" {
			// Built before Berth kept the stamp: the settings this save
			// replaces are the closest to what that build used.
			a.BuildStamp = apps.BuildSettingsStamp(old)
		}
		// A renamed app is a new compose project: its build is not there.
		if old.Name != a.Name {
			a.BuiltAt, a.BuildStamp = 0, ""
		}
	}
	if err := s.nameTaken(a); err != nil {
		return apps.App{}, err
	}
	f := s.data
	f.Apps = slices.Clone(s.data.Apps)
	if i < 0 {
		f.Apps = append(f.Apps, a)
	} else {
		f.Apps[i] = a
	}
	if err := s.write(f); err != nil {
		return apps.App{}, err
	}
	return cloneApp(a), nil
}

func (s *Store) nameTaken(a apps.App) error {
	for _, other := range s.data.Apps {
		if other.ID != a.ID && other.Name == a.Name {
			return fmt.Errorf("another Dockerfile app is named %s: choose another name", a.Name)
		}
	}
	for _, sc := range s.data.Scenarios {
		if sc.Project.Name == a.Name {
			return fmt.Errorf("a compose project with scenarios is named %s: choose another name", a.Name)
		}
	}
	if s.openedIndex(a.Name) >= 0 {
		return fmt.Errorf("a compose project on the Projects screen is named %s: choose another name", a.Name)
	}
	return nil
}

// DeleteApp forgets the Dockerfile app with the given ID; its containers
// and image stay.
func (s *Store) DeleteApp(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	i := s.appIndex(id)
	if i < 0 {
		return apps.ErrNotFound
	}
	f := s.data
	f.Apps = slices.Delete(slices.Clone(s.data.Apps), i, i+1)
	return s.write(f)
}

// MarkBuilt records that a build of app id that started at at succeeded.
// built is the app as that build ran it: when the app was renamed or its
// settings changed meanwhile, the build is not the one they describe and
// nothing is recorded.
func (s *Store) MarkBuilt(id string, at time.Time, built apps.App) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	i := s.appIndex(id)
	if i < 0 {
		return apps.ErrNotFound
	}
	if !sameBuild(s.data.Apps[i], built) {
		return nil
	}
	f := s.data
	f.Apps = slices.Clone(s.data.Apps)
	f.Apps[i].BuiltAt = at.UnixMilli()
	f.Apps[i].BuildStamp = apps.BuildSettingsStamp(f.Apps[i])
	return s.write(f)
}

// ClearBuilt forgets the last build of app id, once its image is removed.
func (s *Store) ClearBuilt(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	i := s.appIndex(id)
	if i < 0 {
		return apps.ErrNotFound
	}
	if s.data.Apps[i].BuiltAt == 0 {
		return nil
	}
	f := s.data
	f.Apps = slices.Clone(s.data.Apps)
	f.Apps[i].BuiltAt, f.Apps[i].BuildStamp = 0, ""
	return s.write(f)
}

// sameBuild reports whether a and b give the same compose spec, the time
// of the last build aside.
func sameBuild(a, b apps.App) bool {
	if a.Normalize() != nil || b.Normalize() != nil {
		return false
	}
	sa, err := apps.Spec(a)
	if err != nil {
		return false
	}
	sb, err := apps.Spec(b)
	return err == nil && bytes.Equal(sa, sb)
}

// appNamed reports whether a Dockerfile app has the project name name.
func (s *Store) appNamed(name string) bool {
	return slices.ContainsFunc(s.data.Apps, func(a apps.App) bool { return a.Name == name })
}

func (s *Store) appIndex(id string) int {
	return slices.IndexFunc(s.data.Apps, func(a apps.App) bool { return a.ID == id })
}

func cloneApp(a apps.App) apps.App {
	a.Ports = slices.Clone(a.Ports)
	a.Env = slices.Clone(a.Env)
	a.Volumes = slices.Clone(a.Volumes)
	a.BuildArgs = slices.Clone(a.BuildArgs)
	return a
}
