//go:build integration

package scenarios

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/docker"
)

// TestRunAppIntegration builds, runs, rebuilds, stops, starts and removes
// a copy of the Dockerfile app in testdata/dockerfile as the project
// berth-dev-app-it, through the Launcher as the Projects screen does, and
// removes everything it made, image included. The removal runs after the
// build folder is gone.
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

	src, err := os.ReadFile(filepath.Join("..", "..", "testdata", "dockerfile", "Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	dir := filepath.Join(root, "app")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), src, 0o600); err != nil {
		t.Fatal(err)
	}

	const name = "berth-dev-app-it"
	store := NewStore(filepath.Join(root, "berth", "scenarios.json"))
	done := make(chan Done, 1)
	var lines []string
	r := NewRunner(cli, func(o Output) { lines = append(lines, o.Lines...) }, func(d Done) { done <- d })
	t.Cleanup(r.Shutdown)
	l := NewLauncher(store, r, cli, engine)

	a, err := l.SaveApp(ctx, apps.App{
		Name:       name,
		Dockerfile: filepath.Join(dir, "Dockerfile"),
		Context:    dir,
		Ports:      []apps.Port{{Container: "8080", Protocol: "tcp"}},
		Env:        []apps.KeyValue{{Key: "PRICE", Value: "$5"}},
		BuildArgs:  []apps.KeyValue{{Key: "GREETING", Value: "hi"}},
		Target:     "final",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Whatever a failure left of the project, and the image if Berth
		// built it; nothing else.
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		res, err := engine.ProjectResources(ctx, name)
		if err != nil {
			t.Errorf("clean up: %v", err)
			return
		}
		var cs, ns, vs []string
		for _, c := range res.Containers {
			cs = append(cs, c.ID)
		}
		for _, n := range res.Networks {
			ns = append(ns, n.ID)
		}
		for _, v := range res.Volumes {
			vs = append(vs, v.Name)
		}
		if err := engine.RemoveProject(ctx, cs, ns, vs); err != nil {
			t.Errorf("clean up: %v", err)
		}
		if id, err := engine.LabelledImage(ctx, a.Image(), apps.Label, a.ID); err == nil && id != "" {
			if err := engine.RemoveImage(ctx, id); err != nil {
				t.Errorf("clean up: %v", err)
			}
		}
	})

	wait := func(action string, start func() (Run, error)) {
		t.Helper()
		if _, err := start(); err != nil {
			t.Fatalf("%s: %v", action, err)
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
	run := func(action string) {
		t.Helper()
		wait(action, func() (Run, error) { return l.RunApp(ctx, a.ID, action) })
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
			if g.Project.Name == name && len(g.Containers) > 0 {
				return g, g.Containers[0], true
			}
		}
		return compose.Group{}, docker.Container{}, false
	}
	// The list can trail a stop or start that has already returned (seen on
	// Docker 28 on CI), so wait briefly for the state instead of reading once.
	waitState := func(want string) string {
		t.Helper()
		_, c, _ := find()
		for deadline := time.Now().Add(10 * time.Second); c.State != want && time.Now().Before(deadline); {
			time.Sleep(100 * time.Millisecond)
			_, c, _ = find()
		}
		return c.State
	}

	run(AppUp)
	waitState("running")
	g, c, ok := find()
	if !ok || c.State != "running" {
		t.Fatalf("no running container after Build & Run: %+v", c)
	}
	if g.App != a.ID || len(g.Project.ConfigFiles) != 0 || g.Project.WorkingDir != dir {
		t.Errorf("group = %+v / app %q; want app %s, no files, folder %s", g.Project, g.App, a.ID, dir)
	}
	for _, p := range c.Ports {
		if p.PublicPort != 0 && p.IP != "127.0.0.1" {
			t.Errorf("port %+v is published beyond 127.0.0.1", p)
		}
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
	if got, _ := store.App(a.ID); got.BuiltAt == 0 {
		t.Error("the build was not recorded")
	}

	renamed := a
	renamed.Name = name + "-2"
	if _, err := l.SaveApp(ctx, renamed); !errors.Is(err, ErrRenameWithContainers) {
		t.Errorf("rename with a container: %v", err)
	}

	run(AppRebuild)
	waitState("running")
	if _, c2, ok := find(); !ok || c2.ID == c.ID || c2.State != "running" {
		t.Errorf("Rebuild & restart did not recreate the container: %+v", c2)
	}

	// Stop, start and remove go on without the build folder.
	if err := os.Rename(dir, dir+"-moved"); err != nil {
		t.Fatal(err)
	}
	run(AppStop)
	if st := waitState("exited"); st != "exited" {
		t.Errorf("after Stop: %s", st)
	}
	run(AppStart)
	if st := waitState("running"); st != "running" {
		t.Errorf("after Start: %s", st)
	}

	res, err := l.AppResources(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 1 || len(res.Networks) != 1 || res.Image != a.Image() {
		t.Fatalf("AppResources = %+v", res)
	}
	sel := AppRemoval{ContainerIDs: []string{res.Containers[0].ID}, NetworkIDs: []string{res.Networks[0].ID}, RemoveImage: true, Forget: true}
	wait(AppRemove, func() (Run, error) { return l.RemoveApp(ctx, a.ID, sel) })
	if _, c, ok := find(); ok {
		t.Errorf("container left after Remove: %+v", c)
	}
	if id, err := engine.LabelledImage(ctx, a.Image(), apps.Label, a.ID); err != nil || id != "" {
		t.Errorf("image %s left after Remove with the image: %q, %v", a.Image(), id, err)
	}
	if _, err := store.App(a.ID); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("the app was not forgotten: %v", err)
	}
}
