//go:build integration

package scenarios

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/docker"
)

// TestRunAppIntegration builds, runs, rebuilds, stops, starts and removes
// the Dockerfile app in testdata/dockerfile as the project
// berth-dev-app-it, and removes everything it made, image included.
func TestRunAppIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)

	api, err := docker.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { api.Close() })
	engine := docker.NewService(api)
	cli := compose.NewCLI(api.DaemonHost())
	if err := cli.Check(ctx); err != nil {
		t.Skipf("no compose CLI: %v", err)
	}

	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	a := apps.App{
		ID:         "berth-dev-it",
		Name:       "berth-dev-app-it",
		Dockerfile: filepath.Join(dir, "Dockerfile"),
		Context:    dir,
		Env:        []apps.KeyValue{{Key: "PRICE", Value: "$5"}},
		BuildArgs:  []apps.KeyValue{{Key: "GREETING", Value: "hi"}},
		Target:     "final",
	}
	if err := a.Normalize(); err != nil {
		t.Fatal(err)
	}
	spec, err := apps.Spec(a)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := cli.DownSpec(ctx, a.Project(), spec, true, func(string) {}); err != nil {
			t.Errorf("clean up: %v", err)
		}
	})

	done := make(chan Done, 1)
	var lines []string
	r := NewRunner(cli, func(o Output) { lines = append(lines, o.Lines...) }, func(d Done) { done <- d })
	t.Cleanup(r.Shutdown)
	run := func(action string, image bool) {
		t.Helper()
		if _, err := r.RunApp(a, AppRun{Action: action, RemoveImage: image}); err != nil {
			t.Fatal(err)
		}
		select {
		case d := <-done:
			if d.Error != "" {
				t.Fatalf("%s: %s\n%q", action, d.Error, lines)
			}
		case <-ctx.Done():
			t.Fatalf("%s did not end", action)
		}
	}
	// The app's one container, from the grouped list as the Containers
	// screen gets it.
	find := func() (compose.Group, docker.Container, bool) {
		t.Helper()
		cs, err := engine.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, g := range compose.GroupContainers(cs) {
			if g.Project.Name == a.Name && len(g.Containers) > 0 {
				return g, g.Containers[0], true
			}
		}
		return compose.Group{}, docker.Container{}, false
	}

	run(AppUp, false)
	g, c, ok := find()
	if !ok || c.State != "running" {
		t.Fatalf("no running container after Build & Run: %+v", c)
	}
	if g.App != a.ID || len(g.Project.ConfigFiles) != 0 || g.Project.WorkingDir != dir {
		t.Errorf("group = %+v / app %q; want app %s, no files, folder %s", g.Project, g.App, a.ID, dir)
	}
	detail, err := engine.Container(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, e := range detail.Env {
		env[e.Name] = e.Value
	}
	if env["PRICE"] != "$5" || env["GREETING"] != "hi" {
		t.Errorf("env = %v; want PRICE=$5 as written and GREETING from the build arg", env)
	}

	run(AppRebuild, false)
	if _, c2, ok := find(); !ok || c2.ID == c.ID || c2.State != "running" {
		t.Errorf("Rebuild & restart did not recreate the container: %+v", c2)
	}

	run(AppStop, false)
	if _, c, _ := find(); c.State != "exited" {
		t.Errorf("after Stop: %s", c.State)
	}
	run(AppStart, false)
	if _, c, _ := find(); c.State != "running" {
		t.Errorf("after Start: %s", c.State)
	}

	run(AppRemove, true)
	if _, c, ok := find(); ok {
		t.Errorf("container left after Remove: %+v", c)
	}
	imgs, _, err := engine.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, img := range imgs {
		for _, tag := range img.RepoTags {
			if tag == a.Image()+":latest" {
				t.Errorf("image %s left after Remove with the image", tag)
			}
		}
	}
}
