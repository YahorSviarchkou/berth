package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// The Projects screen keeps its folder view and its saved scenarios when the
// Docker client could not be created.
func TestProjectsWithoutDocker(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "shop")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := NewApp(nil, errors.New("no docker"), nil, scenarios.NewStore(filepath.Join(dir, "scenarios.json")), "")

	got := a.ProjectFolders([]string{repo})
	if len(got) != 1 || got[0].Repo != repo || !got[0].InRepo {
		t.Errorf("ProjectFolders = %+v, want the repository %s", got, repo)
	}

	sc, err := a.SaveScenario(scenarios.Scenario{
		Name:     "all",
		Project:  compose.Project{Name: "shop", WorkingDir: repo, ConfigFiles: []string{filepath.Join(repo, "compose.yaml")}},
		Services: []string{"web"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.DeleteScenarios("shop", []string{sc.ID}); err != nil {
		t.Errorf("DeleteScenarios: %v", err)
	}
	if left, err := a.Scenarios(); err != nil || len(left) != 0 {
		t.Errorf("after DeleteScenarios: %v, %v", left, err)
	}
}
