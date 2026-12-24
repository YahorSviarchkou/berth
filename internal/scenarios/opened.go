package scenarios

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

// OpenedProjects returns the compose projects opened with Open…, by name.
func (s *Store) OpenedProjects() ([]compose.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return nil, err
	}
	out := slices.Clone(s.data.Opened)
	slices.SortStableFunc(out, func(a, b compose.Project) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// KeepProject keeps p, a compose project opened with Open…, so that the
// Projects screen lists it without a scenario. Compose knows a project by
// its name, so p replaces a kept project of that name.
func (s *Store) KeepProject(p compose.Project) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if p.ConfigFiles == nil {
		p.ConfigFiles = []string{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	if s.appNamed(p.Name) {
		return fmt.Errorf("a Dockerfile app is named %s: rename or remove it first", p.Name)
	}
	i := s.openedIndex(p.Name)
	if i >= 0 && sameProject(s.data.Opened[i], p) {
		return nil
	}
	f := s.data
	f.Opened = slices.Clone(s.data.Opened)
	if i < 0 {
		f.Opened = append(f.Opened, p)
	} else {
		f.Opened[i] = p
	}
	return s.write(f)
}

// ForgetProject forgets the opened project name together with its scenarios
// ids, in one write. It refuses when ids are not all the scenarios the
// project has, so nothing goes that the confirmation did not name.
func (s *Store) ForgetProject(name string, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.load(); err != nil {
		return err
	}
	if s.openedIndex(name) < 0 {
		return fmt.Errorf("%s is not among the opened projects: refresh and try again", name)
	}
	var have []string
	for _, sc := range s.data.Scenarios {
		if sc.Project.Name == name {
			have = append(have, sc.ID)
		}
	}
	want := slices.Clone(ids)
	slices.Sort(have)
	slices.Sort(want)
	if !slices.Equal(have, want) {
		return fmt.Errorf("the scenarios of %s changed meanwhile: refresh and try again", name)
	}
	f := s.data
	// Every entry of that name: a file edited by hand may repeat one.
	f.Opened = slices.DeleteFunc(slices.Clone(s.data.Opened), func(p compose.Project) bool { return p.Name == name })
	f.Scenarios = slices.DeleteFunc(slices.Clone(s.data.Scenarios), func(sc Scenario) bool { return sc.Project.Name == name })
	return s.write(f)
}

func (s *Store) openedIndex(name string) int {
	return slices.IndexFunc(s.data.Opened, func(p compose.Project) bool { return p.Name == name })
}

func sameProject(a, b compose.Project) bool {
	return a.Name == b.Name && a.WorkingDir == b.WorkingDir && slices.Equal(a.ConfigFiles, b.ConfigFiles)
}

// ForgetProject removes the opened project name and its scenarios ids,
// exactly those the confirmation listed, from Berth, unless a run of the
// project is going. Containers are not touched.
func (l *Launcher) ForgetProject(name string, ids []string) error {
	if name == "" {
		return errors.New("no project selected")
	}
	if l.runner.Busy(name) {
		return fmt.Errorf("a run of %s is going: wait for it to end, then remove", name)
	}
	return l.store.ForgetProject(name, ids)
}
