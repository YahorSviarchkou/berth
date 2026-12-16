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

// TestRunnerIntegration runs the compose CLI and an exclusive scenario on
// the berth-dev stand only, and puts the stand back as it found it. It is
// the only integration test that changes the stand: Go runs the tests of
// different packages at the same time.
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

	// Put every service back as it was: containers the test created go,
	// the others are started or stopped to their state before.
	volumes := func() string {
		out, err := exec.Command("docker", "-H", api.DaemonHost(), "volume", "ls", "--quiet", "--filter", "label=com.docker.compose.project="+p.Name).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before, hadVolumes := state(), volumes() != ""
	t.Cleanup(func() {
		if len(before) == 0 {
			// Volumes the test created go too; ones that were there stay.
			if hadVolumes {
				dc("down")
			} else {
				dc("down", "--volumes")
			}
			return
		}
		var remove, start, stop []string
		for svc, st := range state() {
			was, existed := before[svc]
			switch {
			case !existed:
				remove = append(remove, svc)
			case was == "running" && st != "running":
				start = append(start, svc)
			case was != "running" && st == "running":
				stop = append(stop, svc)
			}
		}
		if len(remove) > 0 {
			dc(append([]string{"rm", "--force", "--stop", "--"}, remove...)...)
		}
		if len(stop) > 0 {
			dc(append([]string{"stop", "--"}, stop...)...)
		}
		if len(start) > 0 {
			dc(append([]string{"start", "--"}, start...)...)
		}
	})

	// Every service, those behind profiles too, with its dependencies.
	svcs, err := cli.Services(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]compose.Service)
	for _, s := range svcs {
		byName[s.Name] = s
	}
	for _, name := range []string{"web", "cache", "app", "logger", "worker"} {
		if _, ok := byName[name]; !ok {
			t.Errorf("Services misses %s: %+v", name, svcs)
		}
	}
	if w := byName["worker"]; !slices.Equal(w.Profiles, []string{"tools"}) || !slices.Equal(w.DependsOn, []string{"cache"}) {
		t.Errorf("worker = %+v, want profile tools and dependency cache", w)
	}

	done := make(chan Done, 1)
	var lines []string
	r := NewRunner(cli, func(o Output) { lines = append(lines, o.Lines...) }, func(d Done) { done <- d })
	t.Cleanup(r.Shutdown)

	wait := func(what string) {
		t.Helper()
		select {
		case d := <-done:
			if d.Error != "" {
				t.Fatalf("%s: %s\n%q", what, d.Error, lines)
			}
		case <-ctx.Done():
			t.Fatalf("%s did not end", what)
		}
	}

	// worker sits behind a profile and needs cache; the others must stop.
	sc := Scenario{ID: "it", Name: "worker only", Project: p, Services: []string{"worker", "gone"}, StopOthers: true}
	if _, err := r.Up(sc); err != nil {
		t.Fatal(err)
	}
	wait("Up")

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

	// Stop takes the scenario's own services only.
	if _, err := r.Stop(sc); err != nil {
		t.Fatal(err)
	}
	wait("Stop")
	got = state()
	if got["worker"] != "exited" || got["cache"] != "running" {
		t.Errorf("after Stop: %v, want worker exited and cache still running", got)
	}
}
