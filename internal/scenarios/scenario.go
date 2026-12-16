// Package scenarios keeps scenarios, saved subsets of the services of a
// compose project, and runs them through the compose CLI.
package scenarios

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

// Scenario is a saved subset of the services of one compose project that
// comes up with one click.
type Scenario struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Project keeps the folder and compose files, so the scenario still
	// runs after `down`, when no container carries the labels any more.
	Project  compose.Project `json:"project"`
	Services []string        `json:"services"`
	// StopOthers makes Up first stop the project's other services, all but
	// the scenario's services and what they depend on, and then bring the
	// scenario up.
	StopOthers bool `json:"stopOthers"`
}

// normalize trims the name, drops repeated and empty services and checks
// what is left.
func (s *Scenario) normalize() error {
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return errors.New("give the scenario a name")
	}
	if err := s.Project.Validate(); err != nil {
		return err
	}
	var services []string
	for _, svc := range s.Services {
		svc = strings.TrimSpace(svc)
		if svc == "" || slices.Contains(services, svc) {
			continue
		}
		if err := compose.ValidServiceName(svc); err != nil {
			return err
		}
		services = append(services, svc)
	}
	if len(services) == 0 {
		return errors.New("choose at least one service")
	}
	slices.Sort(services)
	s.Services = services
	if s.Project.ConfigFiles == nil {
		s.Project.ConfigFiles = []string{}
	}
	return nil
}

// conflicts reports a scenario of the same project with the same name, in
// any case, other than s itself.
func (s Scenario) conflicts(other Scenario) error {
	if other.ID != s.ID && other.Project.Name == s.Project.Name && strings.EqualFold(other.Name, s.Name) {
		return fmt.Errorf("%s already has a scenario named %s", s.Project.Name, other.Name)
	}
	return nil
}

// split divides the scenario's services into those the compose files still
// define and those they no longer do.
func (s Scenario) split(all []compose.Service) (present, missing []string) {
	for _, name := range s.Services {
		if slices.ContainsFunc(all, func(svc compose.Service) bool { return svc.Name == name }) {
			present = append(present, name)
		} else {
			missing = append(missing, name)
		}
	}
	return present, missing
}
