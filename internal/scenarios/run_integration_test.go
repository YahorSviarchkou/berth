//go:build integration

package scenarios

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

	// origin is the folder and the files a service's container was created
	// from; the stand may come from another checkout.
	type origin struct{ dir, files string }
	containers := func() (map[string]string, map[string]origin) {
		t.Helper()
		cs, err := engine.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		states, origins := make(map[string]string), make(map[string]origin)
		for _, c := range cs {
			if docker.ContainerProject(c.Labels) == p.Name {
				svc := c.Labels["com.docker.compose.service"]
				states[svc] = c.State
				origins[svc] = origin{c.Labels["com.docker.compose.project.working_dir"], c.Labels["com.docker.compose.project.config_files"]}
			}
		}
		return states, origins
	}
	state := func() map[string]string {
		t.Helper()
		s, _ := containers()
		return s
	}
	// The list can trail a stop or start that has already returned (seen on
	// Docker 28 on CI), so each step waits a little for the states it wants
	// and returns the last ones it saw. A service may be missing when the
	// state wanted is "down"; "down" is any state but running.
	waitStates := func(want map[string]string) map[string]string {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			got, ok := state(), true
			for svc, w := range want {
				if w == "down" {
					ok = ok && got[svc] != "running"
				} else {
					ok = ok && got[svc] == w
				}
			}
			if ok || time.Now().After(deadline) {
				return got
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	dcIn := func(o origin, args ...string) {
		full := []string{"compose", "--project-name=" + p.Name, "--project-directory=" + o.dir}
		for _, f := range strings.Split(o.files, ",") {
			full = append(full, "--file="+f)
		}
		full = append(append(full, "--profile=*"), args...)
		cmd := exec.Command("docker", full...)
		cmd.Env = append(cmd.Environ(), "DOCKER_HOST="+api.DaemonHost())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("docker %v: %v\n%s", full, err, out)
		}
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
	before, origins := containers()
	hadVolumes := volumes() != ""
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
		states, now := containers()
		for svc, st := range states {
			was, existed := before[svc]
			switch {
			case !existed:
				remove = append(remove, svc)
			case now[svc] != origins[svc] && origins[svc].dir != "":
				// Recreated from this checkout: back to where it came from.
				dcIn(origins[svc], "up", "--detach", "--no-deps", "--no-build", "--", svc)
				if was != "running" {
					stop = append(stop, svc)
				}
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

	got := waitStates(map[string]string{
		"worker": "running", "cache": "running", "web": "down", "app": "down", "logger": "down",
	})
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
	got = waitStates(map[string]string{"worker": "exited", "cache": "running"})
	if got["worker"] != "exited" || got["cache"] != "running" {
		t.Errorf("after Stop: %v, want worker exited and cache still running", got)
	}

	// Up all is a plain up -d: the services without a profile come back,
	// worker stays down.
	if _, err := r.UpAll(p); err != nil {
		t.Fatal(err)
	}
	wait("Up all")
	got = waitStates(map[string]string{
		"web": "running", "app": "running", "logger": "running", "cache": "running", "worker": "down",
	})
	for _, svc := range []string{"web", "app", "logger", "cache"} {
		if got[svc] != "running" {
			t.Errorf("%s is %q after Up all; all: %v", svc, got[svc], got)
		}
	}
	if got["worker"] == "running" {
		t.Errorf("Up all started worker, which is behind a profile: %v", got)
	}

	// The conditions from compose config, and the same dependencies in the
	// depends_on label of the container compose just created or kept.
	wantApp := []compose.Dependency{
		{Service: "cache", Condition: compose.ConditionHealthy, Required: true},
		{Service: "seed", Condition: compose.ConditionCompleted, Required: true},
	}
	if a := byName["app"]; !slices.Equal(a.Dependencies, wantApp) {
		t.Errorf("app dependencies = %+v, want %+v", a.Dependencies, wantApp)
	}
	if w := byName["web"]; !slices.Equal(w.Dependencies, []compose.Dependency{{Service: "app", Condition: compose.ConditionStarted, Required: false}}) {
		t.Errorf("web dependencies = %+v, want optional app", w.Dependencies)
	}
	cs, err := engine.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundApp := false
	for _, s := range compose.LabelServices(p.Name, cs) {
		// The label has no required flag: every dependency reads as required.
		if s.Name == "app" {
			foundApp = true
			if !slices.Equal(s.Dependencies, wantApp) {
				t.Errorf("app dependencies from labels = %+v, want %+v", s.Dependencies, wantApp)
			}
		}
	}
	if !foundApp {
		t.Errorf("LabelServices has no app: %+v", compose.LabelServices(p.Name, cs))
	}
}
