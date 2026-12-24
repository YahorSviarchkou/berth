//go:build integration

package scenarios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
			if err := engine.RemoveImage(ctx, id, []string{a.Image() + ":latest"}); err != nil {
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
	checkInheritedLabel(t, ctx, api.DaemonHost(), engine, a)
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

// checkInheritedLabel runs the image of app a in a compose project of its
// own, berth-dev-beta-it, whose service has the app's service name: its
// container inherits the berth.app label, and its group must not count as
// the app's.
func checkInheritedLabel(t *testing.T, ctx context.Context, host string, engine *docker.Service, a apps.App) {
	t.Helper()
	const name = "berth-dev-beta-it"
	file := filepath.Join(t.TempDir(), "compose.yaml")
	spec := "name: " + name + "\nservices:\n  app:\n    image: " + a.Image() + "\n    labels: {berth.test: \"true\"}\n"
	if err := os.WriteFile(file, []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	command := func(args ...string) error {
		cmd := exec.Command("docker", append([]string{"compose", "--project-name=" + name, "--file=" + file}, args...)...)
		cmd.Env = append(cmd.Environ(), "DOCKER_HOST="+host)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("docker compose %v: %w\n%s", args, err, out)
		}
		return nil
	}
	defer func() {
		if err := command("down", "--timeout=1"); err != nil {
			t.Errorf("clean up: %v", err)
		}
	}()
	if err := command("create", "--pull=never"); err != nil {
		t.Fatal(err)
	}
	cs, err := engine.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range compose.GroupContainers(cs) {
		if g.Project.Name != name {
			continue
		}
		if len(g.Containers) != 1 || g.Containers[0].Labels[apps.Label] != a.ID {
			t.Errorf("containers of %s = %+v, want one that inherits %s", name, g.Containers, apps.Label)
		}
		if g.App != "" {
			t.Errorf("%s counts as app %s", name, g.App)
		}
		return
	}
	t.Errorf("no group %s", name)
}

// TestBuildOnlyIntegration builds a copy of testdata/dockerfile as the
// project berth-dev-build-it without a container, runs the built image
// without building, builds a changed Dockerfile beside the running
// container, which then runs an outdated image until Run recreates it, and
// removes everything it made. The app links an env file, which a row
// overrides.
func TestBuildOnlyIntegration(t *testing.T) {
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
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, src, 0o600); err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(root, "shared.env")
	if err := os.WriteFile(envFile, []byte("# linked, not copied\nFROM_FILE=\"file value\"\nOVERRIDE=file\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	const name = "berth-dev-build-it"
	store := NewStore(filepath.Join(root, "berth", "scenarios.json"))
	done := make(chan Done, 1)
	var lines []string
	r := NewRunner(cli, func(o Output) { lines = append(lines, o.Lines...) }, func(d Done) { done <- d })
	t.Cleanup(r.Shutdown)
	l := NewLauncher(store, r, cli, engine)

	a, err := l.SaveApp(ctx, apps.App{
		Name:       name,
		Dockerfile: df,
		Context:    dir,
		EnvFile:    envFile,
		Env:        []apps.KeyValue{{Key: "OVERRIDE", Value: "row"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The first build, left dangling by the second: the test's own.
	var firstImage string
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		res, err := engine.ProjectResources(ctx, name)
		if err != nil {
			t.Errorf("clean up: %v", err)
			return
		}
		defer func() {
			if firstImage == "" {
				return
			}
			if err := engine.RemoveImage(ctx, firstImage, nil); err != nil && !docker.IsNotFound(err) && !strings.Contains(err.Error(), "No such image") {
				t.Errorf("clean up the first image: %v", err)
			}
		}()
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
			if err := engine.RemoveImage(ctx, id, []string{a.Image() + ":latest"}); err != nil {
				t.Errorf("clean up: %v", err)
			}
		}
	})

	run := func(action string) {
		t.Helper()
		if _, err := l.RunApp(ctx, a.ID, action); err != nil {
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
	containers := func() []docker.Container {
		t.Helper()
		cs, err := engine.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return appContainers(cs, a)
	}
	running := func() docker.Container {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
			if cs := containers(); len(cs) == 1 && cs[0].State == "running" {
				return cs[0]
			}
		}
		t.Fatalf("no running container: %+v", containers())
		return docker.Container{}
	}

	if _, err := l.RunApp(ctx, a.ID, AppRunImage); !errors.Is(err, ErrNotBuilt) {
		t.Fatalf("Run before a build: %v", err)
	}

	run(AppBuild)
	img, err := l.AppImage(ctx, a.ID)
	if err != nil || img.ID == "" || img.Outdated {
		t.Fatalf("AppImage after Build only = %+v, %v", img, err)
	}
	firstImage = img.ID
	if cs := containers(); len(cs) != 0 {
		t.Errorf("Build only created containers: %+v", cs)
	}
	if got, _ := store.App(a.ID); got.BuiltAt == 0 {
		t.Error("Build only was not recorded")
	}
	// The Images screen finds the Dockerfile on the image, as the spec
	// came on stdin and left no compose file to read.
	imgs, _, err := engine.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, i := range imgs {
		if strings.TrimPrefix(i.ID, "sha256:") != strings.TrimPrefix(img.ID, "sha256:") {
			continue
		}
		found = true
		if got, want := compose.ImageSource(i, nil), (compose.Source{Kind: "local", Path: df}); got != want {
			t.Errorf("source of the built image = %+v, want %+v", got, want)
		}
	}
	if !found {
		t.Errorf("image %s is not in the list", img.ID)
	}

	run(AppRunImage)
	c := running()
	if strings.TrimPrefix(c.ImageID, "sha256:") != strings.TrimPrefix(img.ID, "sha256:") {
		t.Errorf("Run did not use the built image: %s, want %s", c.ImageID, img.ID)
	}
	if after, _ := l.AppImage(ctx, a.ID); after.ID != img.ID {
		t.Errorf("Run built a new image: %s, was %s", after.ID, img.ID)
	}
	detail, err := engine.Container(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{}
	for _, e := range detail.Env {
		env[e.Name] = e.Value
	}
	if env["FROM_FILE"] != "file value" || env["OVERRIDE"] != "row" {
		t.Errorf("env = %v; want FROM_FILE from the file, unquoted, and OVERRIDE from the row", env)
	}

	// Build image: a changed Dockerfile, the container keeps running.
	if err := os.WriteFile(df, append(src, []byte("\nENV BERTH_BUILD=2\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	run(AppBuild)
	if c2 := running(); c2.ID != c.ID {
		t.Errorf("Build image replaced the container: %s, was %s", c2.ID, c.ID)
	}
	if img, err := l.AppImage(ctx, a.ID); err != nil || !img.Outdated {
		t.Errorf("AppImage after Build image = %+v, %v; want outdated", img, err)
	}
	// Restart to use the new image.
	run(AppRunImage)
	if c3 := running(); c3.ID == c.ID {
		t.Error("Run did not recreate the container on the new image")
	}
	if img, err := l.AppImage(ctx, a.ID); err != nil || img.Outdated {
		t.Errorf("AppImage after recreating = %+v, %v", img, err)
	}

	// A linked env file that is gone stops the next run with its path.
	if err := os.Remove(envFile); err != nil {
		t.Fatal(err)
	}
	if _, err := l.RunApp(ctx, a.ID, AppRunImage); !errors.Is(err, apps.ErrEnvFileMissing) {
		t.Errorf("Run without the env file: %v", err)
	}

	res, err := l.AppResources(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	sel := AppRemoval{RemoveImage: true, Forget: true}
	for _, c := range res.Containers {
		sel.ContainerIDs = append(sel.ContainerIDs, c.ID)
	}
	for _, n := range res.Networks {
		sel.NetworkIDs = append(sel.NetworkIDs, n.ID)
	}
	if _, err := l.RemoveApp(ctx, a.ID, sel); err != nil {
		t.Fatal(err)
	}
	select {
	case d := <-done:
		if d.Error != "" {
			t.Fatalf("remove: %s", d.Error)
		}
	case <-ctx.Done():
		t.Fatal("remove did not end")
	}
	if id, err := engine.LabelledImage(ctx, a.Image(), apps.Label, a.ID); err != nil || id != "" {
		t.Errorf("image left after Remove: %q, %v", id, err)
	}
}
