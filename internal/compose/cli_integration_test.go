//go:build integration

package compose

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// TestCLIIntegration runs docker compose against the berth-dev stand only:
// it brings up the worker service, which sits behind a profile, and leaves
// the stand as it found it.
func TestCLIIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	// Cleanups run last in, first out: the stand cleanup still has ctx.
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
	p := Project{Name: "berth-dev", WorkingDir: dir, ConfigFiles: []string{filepath.Join(dir, "compose.yaml")}}
	c := NewCLI(api.DaemonHost())
	if err := c.Check(ctx); err != nil {
		t.Skipf("no compose CLI: %v", err)
	}

	// state returns the state of each berth-dev container by service.
	state := func() map[string]string {
		t.Helper()
		cs, err := engine.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		out := make(map[string]string)
		for _, ct := range cs {
			if ct.Labels[labelProject] == p.Name {
				out[ct.Labels[labelService]] = ct.State
			}
		}
		return out
	}
	run := func(args ...string) {
		if err := c.stream(context.Background(), dir, append(baseArgs(p), args...), func(l string) { t.Log(l) }); err != nil {
			t.Errorf("docker compose %v: %v", args, err)
		}
	}

	before := state()
	t.Cleanup(func() {
		if len(before) == 0 {
			// The stand was down: remove everything the test created.
			run("down", "--volumes")
			return
		}
		run("rm", "--force", "--stop", "--", "worker")
		var started []string
		for svc, st := range state() {
			if st == "running" && before[svc] != "running" {
				started = append(started, svc)
			}
		}
		if len(started) > 0 {
			run(append([]string{"stop", "--"}, started...)...)
		}
	})

	svcs, err := c.Services(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]Service)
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

	var lines []string
	if err := c.Up(ctx, p, []string{"worker"}, func(l string) { lines = append(lines, l) }); err != nil {
		t.Fatalf("Up worker: %v\n%q", err, lines)
	}
	if len(lines) == 0 {
		t.Error("Up printed nothing")
	}
	after := state()
	if after["worker"] != "running" || after["cache"] != "running" {
		t.Errorf("after Up worker: %v, want worker and its dependency cache running", after)
	}

	if err := c.Stop(ctx, p, []string{"worker"}, func(string) {}); err != nil {
		t.Fatalf("Stop worker: %v", err)
	}
	after = state()
	if after["worker"] != "exited" || after["cache"] != "running" {
		t.Errorf("after Stop worker: %v, want worker exited and cache still running", after)
	}
}
