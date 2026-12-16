//go:build integration

package scenarios

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/docker"
)

// TestRunnerIntegration runs an exclusive scenario on the berth-dev stand
// only, and puts the stand back as it found it.
func TestRunnerIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)

	api, err := docker.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { api.Close() })
	engine := docker.NewService(api)

	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "compose"))
	if err != nil {
		t.Fatal(err)
	}
	p := compose.Project{Name: "berth-dev", WorkingDir: dir, ConfigFiles: []string{filepath.Join(dir, "compose.yaml")}}
	cli := compose.NewCLI(api.DaemonHost())
	if err := cli.Check(ctx); err != nil {
		t.Skipf("no compose CLI: %v", err)
	}

	state := func() map[string]string {
		t.Helper()
		cs, err := engine.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := make(map[string]string)
		for _, c := range cs {
			if c.Labels["com.docker.compose.project"] == p.Name {
				out[c.Labels["com.docker.compose.service"]] = c.State
			}
		}
		return out
	}
	dc := func(args ...string) {
		full := append([]string{"compose", "--project-name=" + p.Name, "--file=" + p.ConfigFiles[0], "--profile=*"}, args...)
		cmd := exec.Command("docker", full...)
		cmd.Env = append(cmd.Environ(), "DOCKER_HOST="+api.DaemonHost())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("docker %v: %v\n%s", full, err, out)
		}
	}

	before := state()
	t.Cleanup(func() {
		if len(before) == 0 {
			dc("down", "--volumes")
			return
		}
		dc("rm", "--force", "--stop", "--", "worker")
		var restart []string
		for svc, st := range before {
			if st == "running" {
				restart = append(restart, svc)
			}
		}
		if len(restart) > 0 {
			dc(append([]string{"start", "--"}, restart...)...)
		}
	})

	done := make(chan Done, 1)
	var lines []string
	r := NewRunner(cli, func(o Output) { lines = append(lines, o.Lines...) }, func(d Done) { done <- d })
	t.Cleanup(r.Shutdown)

	sc := Scenario{ID: "it", Name: "worker only", Project: p, Services: []string{"worker", "gone"}, StopOthers: true}
	if _, err := r.Up(sc); err != nil {
		t.Fatal(err)
	}
	select {
	case d := <-done:
		if d.Error != "" {
			t.Fatalf("Up: %s\n%q", d.Error, lines)
		}
	case <-ctx.Done():
		t.Fatal("Up did not end")
	}

	got := state()
	for svc, want := range map[string]string{"worker": "running", "cache": "running"} {
		if got[svc] != want {
			t.Errorf("%s is %q, want %s; all: %v", svc, got[svc], want, got)
		}
	}
	for _, svc := range []string{"web", "app", "logger"} {
		if got[svc] == "running" {
			t.Errorf("%s still runs after an exclusive Up: %v", svc, got)
		}
	}
	if !slices.Contains(lines, "Skipped, not in the compose files: gone") {
		t.Errorf("output does not say gone was skipped: %q", lines)
	}
}
