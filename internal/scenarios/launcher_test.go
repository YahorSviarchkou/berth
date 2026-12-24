package scenarios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	cerrdefs "github.com/containerd/errdefs"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/docker"
)

// fakeDocker records the Docker API calls of the Launcher.
type fakeDocker struct {
	mu         sync.Mutex
	containers []docker.Container
	res        docker.ProjectResources
	// images maps an image ref to its ID and berth.app label.
	images map[string][2]string
	// gone are containers that vanish before a start or stop reaches them.
	gone   map[string]bool
	rmiErr error
	calls  []string
}

func (f *fakeDocker) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeDocker) Containers(context.Context) ([]docker.Container, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.containers), nil
}

func (f *fakeDocker) ProjectResources(_ context.Context, project string) (docker.ProjectResources, error) {
	res := f.res
	res.Project = project
	res.Containers = slices.Clone(res.Containers)
	res.Volumes = slices.Clone(res.Volumes)
	return res, nil
}

func (f *fakeDocker) RemoveProject(_ context.Context, cs, ns, vs []string) error {
	f.record("remove " + strings.Join(cs, ",") + " | " + strings.Join(ns, ",") + " | " + strings.Join(vs, ","))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers = slices.DeleteFunc(f.containers, func(c docker.Container) bool { return slices.Contains(cs, c.ID) })
	return nil
}

func (f *fakeDocker) LabelledImage(_ context.Context, ref, key, value string) (string, error) {
	img, ok := f.images[ref]
	if !ok || key != apps.Label || img[1] != value {
		return "", nil
	}
	return img[0], nil
}

func (f *fakeDocker) RemoveImageRef(_ context.Context, ref, id string) error {
	f.record("rmi " + ref + " " + id)
	return f.rmiErr
}

func (f *fakeDocker) Start(_ context.Context, id string) error {
	return f.act("start", id)
}

func (f *fakeDocker) Stop(_ context.Context, id string) error {
	return f.act("stop", id)
}

func (f *fakeDocker) act(verb, id string) error {
	if f.gone[id] {
		return fmt.Errorf("%s %s: %w", verb, id, cerrdefs.ErrNotFound)
	}
	f.record(verb + " " + id)
	if id == "broken" {
		return fmt.Errorf("%s %s: boom", verb, id)
	}
	return nil
}

// fakeFiles stands for the compose CLI's file reading.
type fakeFiles struct {
	project  compose.Project
	openErr  error
	checkErr error
	checked  int
}

func (f *fakeFiles) ProjectFromFile(context.Context, string) (compose.Project, error) {
	return f.project, f.openErr
}

func (f *fakeFiles) CheckSpec(context.Context, compose.Project, []byte) error {
	f.checked++
	return f.checkErr
}

// appContainer is a container compose created in project, of app when
// app is set.
func appContainer(id, name, app, project, state string, ports ...docker.Port) docker.Container {
	labels := map[string]string{docker.ProjectLabel: project, docker.OneoffLabel: "False"}
	if app != "" {
		labels[apps.Label] = app
	}
	return docker.Container{ID: id, Name: name, State: state, Labels: labels, Ports: ports}
}

func newLauncher(t *testing.T, d *fakeDocker, files *fakeFiles) (*Launcher, *Store, *recorder) {
	t.Helper()
	return newLauncherWith(t, d, files, &fakeCompose{})
}

func newLauncherWith(t *testing.T, d *fakeDocker, files *fakeFiles, c *fakeCompose) (*Launcher, *Store, *recorder) {
	t.Helper()
	s, _ := newTestStore(t)
	r, rec := newRunner(t, c)
	l := NewLauncher(s, r, files, d)
	l.answers = func(context.Context, int) bool { return false }
	return l, s, rec
}

func savedApp(t *testing.T, s *Store, name string) apps.App {
	t.Helper()
	a := dockerApp(t, name)
	a.ID = ""
	saved, err := s.SaveApp(a)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func TestLauncherRenameNeedsNoContainers(t *testing.T) {
	d := &fakeDocker{}
	l, s, _ := newLauncher(t, d, &fakeFiles{})
	web := savedApp(t, s, "web")
	d.containers = []docker.Container{appContainer("c1", "web-app-1", web.ID, "web", "exited")}

	renamed := web
	renamed.Name = "shop"
	if _, err := l.SaveApp(context.Background(), renamed); !errors.Is(err, ErrRenameWithContainers) {
		t.Errorf("rename with a container: err = %v", err)
	}
	// Other changes save while the container is there.
	edited := web
	edited.Restart = "always"
	if _, err := l.SaveApp(context.Background(), edited); err != nil {
		t.Errorf("edit with a container: %v", err)
	}
	// The old project's network, named volume and image would be orphaned.
	d.containers = nil
	d.res = docker.ProjectResources{
		Networks: []docker.ProjectNetwork{{ID: "n1", Name: "web_default"}},
		Volumes:  []docker.ProjectVolume{{Name: "web-data"}, {Name: strings.Repeat("a", 64), Anonymous: true}},
	}
	d.images = map[string][2]string{"web-app": {"sha256:img", web.ID}}
	_, err := l.SaveApp(context.Background(), renamed)
	if err == nil || !strings.Contains(err.Error(), "network web_default, volume web-data, image web-app") {
		t.Errorf("rename with leftovers: err = %v", err)
	}
	d.res = docker.ProjectResources{}
	d.images = nil
	if got, err := l.SaveApp(context.Background(), renamed); err != nil || got.Name != "shop" {
		t.Errorf("rename without containers = %+v, %v", got, err)
	}
}

// Nothing of an app saves while a run of it is going: a rename would let a
// second build run beside the first, and the run uses the old settings.
func TestLauncherSaveWaitsForTheRun(t *testing.T) {
	c := &fakeCompose{block: true, started: make(chan struct{})}
	l, s, rec := newLauncherWith(t, &fakeDocker{}, &fakeFiles{}, c)
	web := savedApp(t, s, "web")
	run, err := l.RunApp(context.Background(), web.ID, AppUp)
	if err != nil {
		t.Fatal(err)
	}
	<-c.started
	for _, change := range []func(*apps.App){
		func(a *apps.App) { a.Name = "shop" },
		func(a *apps.App) { a.Restart = "always" },
	} {
		a := web
		change(&a)
		if _, err := l.SaveApp(context.Background(), a); err == nil || !strings.Contains(err.Error(), "a run of web is going") {
			t.Errorf("save during a build: err = %v", err)
		}
	}
	l.runner.Cancel(run.ID)
	rec.wait(t)
	if _, err := l.SaveApp(context.Background(), web); err != nil {
		t.Errorf("save after the run: %v", err)
	}
}

func TestLauncherSaveChecks(t *testing.T) {
	d := &fakeDocker{containers: []docker.Container{appContainer("c1", "shop-db-1", "", "shop", "running")}}
	files := &fakeFiles{}
	l, _, _ := newLauncher(t, d, files)
	if _, err := l.SaveApp(context.Background(), apps.App{Name: "shop", Dockerfile: dockerApp(t, "x").Dockerfile, Context: t.TempDir()}); err == nil {
		t.Error("an app took the name of a compose project on Docker")
	}

	a := dockerApp(t, "web")
	a.ID = ""
	a.EnvFile = filepath.Join(t.TempDir(), "prod.env")
	if _, err := l.SaveApp(context.Background(), a); !errors.Is(err, apps.ErrEnvFileMissing) || !strings.Contains(err.Error(), a.EnvFile) {
		t.Errorf("missing env file: err = %v", err)
	}
	if err := os.WriteFile(a.EnvFile, []byte("X=$"), 0o600); err != nil {
		t.Fatal(err)
	}
	files.checkErr = errors.New("docker compose config: invalid template")
	_, err := l.SaveApp(context.Background(), a)
	if err == nil || !strings.Contains(err.Error(), "compose cannot use the env file "+a.EnvFile) || !strings.Contains(err.Error(), "invalid template") {
		t.Errorf("bad env file: err = %v", err)
	}
	// Compose quotes the rest of the line it cannot read: a secret must not
	// reach the form.
	for msg, want := range map[string]string{
		`docker compose config: failed to read ` + a.EnvFile + `: line 3: unterminated quoted value "s3cret-token`: ": line 3: unterminated quoted value",
		`docker compose config: failed to read ` + a.EnvFile + `: Invalid template: "${BROKEN s3cret"`:             ": invalid template",
		`docker compose config: 's3cret' is odd`:                                                                   ": compose cannot read it",
	} {
		files.checkErr = errors.New(msg)
		_, err := l.SaveApp(context.Background(), a)
		if err == nil || strings.Contains(err.Error(), "s3cret") || !strings.HasSuffix(err.Error(), a.EnvFile+want) {
			t.Errorf("%s: err = %v", msg, err)
		}
	}
	files.checkErr = nil
	if _, err := l.SaveApp(context.Background(), a); err != nil || files.checked != 5 {
		t.Errorf("good .env: err = %v, checked %d times", err, files.checked)
	}
}

func TestLauncherCheckPorts(t *testing.T) {
	d := &fakeDocker{}
	l, s, _ := newLauncher(t, d, &fakeFiles{})
	web := savedApp(t, s, "web")
	d.containers = []docker.Container{
		appContainer("c1", "web-app-1", web.ID, "web", "running", docker.Port{PublicPort: 8080, Type: "tcp"}),
		appContainer("c2", "db-1", "", "db", "running", docker.Port{PublicPort: 5432, Type: "tcp"}, docker.Port{PublicPort: 5432, Type: "tcp"}),
		appContainer("c3", "old-1", "", "old", "exited", docker.Port{PublicPort: 9000, Type: "tcp"}),
		// The app's label in another project: not the app's container.
		appContainer("c4", "copy-app-1", web.ID, "copy", "running", docker.Port{PublicPort: 7000, Type: "tcp"}),
	}
	var dialed []int
	var mu sync.Mutex
	l.answers = func(_ context.Context, p int) bool {
		mu.Lock()
		defer mu.Unlock()
		dialed = append(dialed, p)
		return true
	}
	ports := []apps.Port{
		{Host: "8080", Container: "80", Protocol: "tcp"},
		{Host: "5432", Container: "5432", Protocol: "tcp"},
		{Host: "5432", Container: "5433", Protocol: "tcp"},
		{Host: "7000", Container: "70", Protocol: "tcp"},
	}
	got, err := l.CheckPorts(context.Background(), web.ID, ports)
	if err != nil {
		t.Fatal(err)
	}
	want := []apps.PortWarning{
		{Port: "5432/tcp", Text: "Port 5432 is published by db-1"},
		{Port: "7000/tcp", Text: "Port 7000 is published by copy-app-1"},
	}
	if !reflect.DeepEqual(got, want) || len(dialed) != 0 {
		t.Errorf("CheckPorts = %+v, dialed %v; want %+v and no dial of the app's own 8080", got, dialed, want)
	}
}

func TestLauncherStartStopNeedNoFolder(t *testing.T) {
	d := &fakeDocker{}
	l, s, rec := newLauncher(t, d, &fakeFiles{})
	web := savedApp(t, s, "web")
	d.containers = []docker.Container{
		appContainer("c1", "web-app-1", web.ID, "web", "running"),
		appContainer("c2", "api-app-1", "other", "api", "running"),
		appContainer("c3", "web-app-run-1", web.ID, "web", "exited"),
	}
	d.containers[2].Labels[docker.OneoffLabel] = "True"
	if err := os.RemoveAll(web.Context); err != nil {
		t.Fatal(err)
	}
	if _, err := l.RunApp(context.Background(), web.ID, AppStop); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Fatalf("stop: %+v", done)
	}
	if _, err := l.RunApp(context.Background(), web.ID, AppStart); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Fatalf("start: %+v", done)
	}
	if !reflect.DeepEqual(d.calls, []string{"stop c1", "start c1"}) {
		t.Errorf("calls = %q, want only the app's container", d.calls)
	}
}

// A container removed between the list and the call is skipped; a failure
// names the container.
func TestLauncherStartStopGoneOrFailing(t *testing.T) {
	d := &fakeDocker{gone: map[string]bool{"c1": true}}
	l, s, rec := newLauncher(t, d, &fakeFiles{})
	web := savedApp(t, s, "web")
	d.containers = []docker.Container{appContainer("c1", "web-app-1", web.ID, "web", "exited")}
	if _, err := l.RunApp(context.Background(), web.ID, AppStart); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" || !slices.Contains(rec.lines, "web-app-1 is gone") {
		t.Errorf("gone: %+v, lines %q", done, rec.lines)
	}
	d.containers = []docker.Container{appContainer("broken", "web-app-2", web.ID, "web", "exited")}
	if _, err := l.RunApp(context.Background(), web.ID, AppStart); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); !strings.HasPrefix(done.Error, "web-app-2: ") {
		t.Errorf("failing: %+v, want the container's name", done)
	}
}

func TestLauncherRemoveApp(t *testing.T) {
	d := &fakeDocker{}
	l, s, rec := newLauncher(t, d, &fakeFiles{})
	web := dockerApp(t, "web")
	web.ID = ""
	web.Volumes = []apps.Volume{{Kind: "volume", Source: "web-data", Target: "/data"}}
	web, err := s.SaveApp(web)
	if err != nil {
		t.Fatal(err)
	}
	d.containers = []docker.Container{
		appContainer("c1", "web-app-1", web.ID, "web", "running"),
		appContainer("c9", "web-stranger-1", "", "web", "running"),
	}
	mine, theirs := strings.Repeat("a", 64), strings.Repeat("b", 64)
	d.res = docker.ProjectResources{
		Containers: []docker.ProjectContainer{
			{ID: "c1", Name: "web-app-1", Volumes: []string{"web-data", mine}},
			{ID: "c9", Name: "web-stranger-1", Volumes: []string{theirs}},
		},
		Networks: []docker.ProjectNetwork{{ID: "n1", Name: "web_default"}},
		Volumes: []docker.ProjectVolume{
			{Name: "web-data"}, {Name: "web_cache"},
			{Name: mine, Anonymous: true}, {Name: theirs, Anonymous: true},
		},
	}
	d.images = map[string][2]string{"web-app": {"sha256:img", web.ID}}

	res, err := l.AppResources(context.Background(), web.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 1 || res.Containers[0].ID != "c1" || res.Image != "web-app" || res.ImageID != "sha256:img" {
		t.Errorf("AppResources = %+v", res)
	}
	var names []string
	for _, v := range res.Volumes {
		names = append(names, v.Name)
	}
	if want := []string{"web-data", "web_cache", mine}; !reflect.DeepEqual(names, want) {
		t.Errorf("volumes = %q, want the labelled ones and the one the app mounts", names)
	}

	// Anything the app does not own is refused before anything is removed.
	for _, sel := range []AppRemoval{
		{ContainerIDs: []string{"c9"}},
		{NetworkIDs: []string{"n2"}},
		{VolumeNames: []string{theirs}},
	} {
		if _, err := l.RemoveApp(context.Background(), web.ID, sel); err == nil || !strings.Contains(err.Error(), "is not part of web") {
			t.Errorf("RemoveApp(%+v) = %v", sel, err)
		}
	}
	if len(d.calls) != 0 {
		t.Fatalf("calls after refusals = %q", d.calls)
	}

	// The build folder is gone: removing needs none of it.
	if err := os.RemoveAll(web.Context); err != nil {
		t.Fatal(err)
	}
	sel := AppRemoval{ContainerIDs: []string{"c1"}, NetworkIDs: []string{"n1"}, VolumeNames: []string{"web-data"}, RemoveImage: true, Forget: true}
	if _, err := l.RemoveApp(context.Background(), web.ID, sel); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Fatalf("remove: %+v", done)
	}
	if want := []string{"remove c1 | n1 | web-data", "rmi web-app sha256:img"}; !reflect.DeepEqual(d.calls, want) {
		t.Errorf("calls = %q, want %q", d.calls, want)
	}
	if _, err := s.App(web.ID); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("the app was not forgotten: %v", err)
	}
}

// An image another container uses is said in the dialog and stays; the
// rest goes, and the app is forgotten. So is it when removing the image
// fails.
func TestLauncherRemoveAppImageInUse(t *testing.T) {
	d := &fakeDocker{}
	l, s, rec := newLauncher(t, d, &fakeFiles{})
	web := savedApp(t, s, "web")
	app := appContainer("c1", "web-app-1", web.ID, "web", "exited")
	app.ImageID = "sha256:img"
	user := appContainer("c5", "debug-1", "", "debug", "exited")
	user.ImageID = "sha256:img"
	// docker run of the app's image: the image's labels, not compose's.
	run := docker.Container{ID: "c6", Name: "by-hand", State: "exited", ImageID: "sha256:img", Labels: map[string]string{apps.Label: web.ID, docker.ProjectLabel: "web"}}
	d.containers = []docker.Container{app, user, run}
	d.res = docker.ProjectResources{Containers: []docker.ProjectContainer{{ID: "c1", Name: "web-app-1"}, {ID: "c6", Name: "by-hand"}}}
	d.images = map[string][2]string{"web-app": {"sha256:img", web.ID}}

	res, err := l.AppResources(context.Background(), web.ID)
	if err != nil || !reflect.DeepEqual(res.ImageUsers, []string{"by-hand", "debug-1"}) || len(res.Containers) != 1 {
		t.Fatalf("AppResources = %+v, %v; want only c1 as the app's and by-hand and debug-1 using the image", res, err)
	}
	if _, err := l.RemoveApp(context.Background(), web.ID, AppRemoval{ContainerIDs: []string{"c1"}, RemoveImage: true, Forget: true}); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" || !slices.Contains(rec.lines, "Kept the image web-app: by-hand, debug-1 use it") {
		t.Errorf("done %+v, lines %q", done, rec.lines)
	}
	if want := []string{"remove c1 |  | "}; !reflect.DeepEqual(d.calls, want) {
		t.Errorf("calls = %q, want no rmi", d.calls)
	}
	if _, err := s.App(web.ID); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("the app was not forgotten: %v", err)
	}

	shop := savedApp(t, s, "shop")
	d.containers, d.res, d.calls = nil, docker.ProjectResources{}, nil
	d.images = map[string][2]string{"shop-app": {"sha256:img2", shop.ID}}
	d.rmiErr = errors.New("remove image shop-app: boom")
	if _, err := l.RemoveApp(context.Background(), shop.ID, AppRemoval{RemoveImage: true, Forget: true}); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); !strings.Contains(done.Error, "boom") {
		t.Errorf("done %+v, want the image error", done)
	}
	if _, err := s.App(shop.ID); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("a failed image removal kept the app: %v", err)
	}
}

// An image of the app's name that another app or a user built is not the
// app's to remove.
func TestLauncherKeepsOtherImages(t *testing.T) {
	d := &fakeDocker{}
	l, s, rec := newLauncher(t, d, &fakeFiles{})
	web := savedApp(t, s, "web")
	d.images = map[string][2]string{"web-app": {"sha256:other", "someone-else"}}
	res, err := l.AppResources(context.Background(), web.ID)
	if err != nil || res.Image != "" {
		t.Fatalf("AppResources = %+v, %v", res, err)
	}
	if _, err := l.RemoveApp(context.Background(), web.ID, AppRemoval{RemoveImage: true}); err == nil {
		t.Error("removing a foreign image started a run")
	}
	if _, err := l.RemoveApp(context.Background(), web.ID, AppRemoval{RemoveImage: true, Forget: true}); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" || len(d.calls) != 0 {
		t.Errorf("done %+v, calls %q", done, d.calls)
	}
}

func TestLauncherOpenPath(t *testing.T) {
	dir := t.TempDir()
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, []byte("FROM alpine\nEXPOSE 80\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cf := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(cf, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	files := &fakeFiles{project: compose.Project{Name: "shop", WorkingDir: dir, ConfigFiles: []string{cf}}}
	d := &fakeDocker{containers: []docker.Container{appContainer("c1", "x", "", filepath.Base(dir), "running")}}
	l, s, _ := newLauncher(t, d, files)

	if _, err := l.OpenPath(context.Background(), df, true); err == nil || !strings.Contains(err.Error(), "is a Dockerfile") {
		t.Errorf("compose only, a Dockerfile: err = %v", err)
	}
	got, err := l.OpenPath(context.Background(), df, false)
	if err != nil || got.Kind != KindDockerfile || got.App.Name == filepath.Base(dir) {
		t.Errorf("a Dockerfile = %+v, %v; want a name the project on Docker does not have", got.App, err)
	}
	got, err = l.OpenPath(context.Background(), cf, true)
	if err != nil || got.Kind != KindCompose || got.Project.Name != "shop" {
		t.Errorf("a compose file = %+v, %v", got, err)
	}
	// Nothing is stored until a scenario is.
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Errorf("scenarios after open = %+v, %v", list, err)
	}
	if _, err := os.Stat(s.path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the store was written: %v", err)
	}

	savedApp(t, s, "shop")
	if _, err := l.OpenPath(context.Background(), cf, true); err == nil || !strings.Contains(err.Error(), "Dockerfile app is named shop") {
		t.Errorf("a compose project named as an app: err = %v", err)
	}
}

// Build only builds and records the build; Run starts the image that is
// there without building, and says so when there is none; a build while
// the container runs marks it outdated until it is recreated; removing the
// image forgets the build.
func TestLauncherBuildOnlyThenRun(t *testing.T) {
	d := &fakeDocker{}
	c := &fakeCompose{}
	l, s, rec := newLauncherWith(t, d, &fakeFiles{}, c)
	web := savedApp(t, s, "web")

	if _, err := l.RunApp(context.Background(), web.ID, AppRunImage); !errors.Is(err, ErrNotBuilt) || !strings.Contains(err.Error(), "web-app") {
		t.Errorf("Run before a build: err = %v", err)
	}
	if img, err := l.AppImage(context.Background(), web.ID); err != nil || img != (AppImage{}) {
		t.Errorf("AppImage before a build = %+v, %v", img, err)
	}

	if _, err := l.RunApp(context.Background(), web.ID, AppBuild); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Fatalf("build: %+v", done)
	}
	if got, _ := s.App(web.ID); got.BuiltAt == 0 {
		t.Error("Build only was not recorded")
	}
	d.images = map[string][2]string{"web-app": {"sha256:one", web.ID}}

	if _, err := l.RunApp(context.Background(), web.ID, AppRunImage); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Fatalf("run: %+v", done)
	}
	if want := []string{"build spec web", "up spec web build=false recreate=true"}; len(c.calls) != 2 ||
		!strings.HasPrefix(c.calls[0], want[0]) || !strings.HasPrefix(c.calls[1], want[1]) {
		t.Errorf("compose calls = %q, want %q", c.calls, want)
	}

	// The container runs the image it was created from.
	ctr := appContainer("c1", "web-app-1", web.ID, "web", "running")
	ctr.ImageID = "sha256:one"
	d.containers = []docker.Container{ctr}
	if img, _ := l.AppImage(context.Background(), web.ID); img.ID != "sha256:one" || img.Outdated {
		t.Errorf("AppImage after Run = %+v", img)
	}
	// Build image: a new image, the container is left as it is.
	d.images["web-app"] = [2]string{"sha256:two", web.ID}
	rec.lines = nil
	if _, err := l.RunApp(context.Background(), web.ID, AppBuild); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" || !slices.ContainsFunc(rec.lines, func(l string) bool { return strings.Contains(l, "Restart to use the new image") }) {
		t.Errorf("build with a container: %+v, lines %q", done, rec.lines)
	}
	if img, _ := l.AppImage(context.Background(), web.ID); !img.Outdated {
		t.Errorf("AppImage after Build image = %+v, want outdated", img)
	}
	if len(d.calls) != 0 {
		t.Errorf("Build image touched the container: %q", d.calls)
	}
	// Recreated from the new image.
	d.containers[0].ImageID = "sha256:two"
	if img, _ := l.AppImage(context.Background(), web.ID); img.Outdated {
		t.Errorf("AppImage after recreating = %+v", img)
	}

	// New settings saved and built while the container runs: same image,
	// but the container carries the old settings stamp.
	old, err := apps.SettingsStamp(web)
	if err != nil {
		t.Fatal(err)
	}
	d.containers[0].Labels[apps.SettingsLabel] = old
	if img, _ := l.AppImage(context.Background(), web.ID); img.SettingsChanged {
		t.Errorf("AppImage with current settings = %+v", img)
	}
	changed := web
	changed.Env = []apps.KeyValue{{Key: "MODE", Value: "prod"}}
	if _, err := l.SaveApp(context.Background(), changed); err != nil {
		t.Fatal(err)
	}
	rec.lines = nil
	if _, err := l.RunApp(context.Background(), web.ID, AppBuild); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" || !slices.ContainsFunc(rec.lines, func(l string) bool { return strings.Contains(l, "Restart to apply them") }) {
		t.Errorf("build with new settings: %+v, lines %q", done, rec.lines)
	}
	if img, _ := l.AppImage(context.Background(), web.ID); !img.SettingsChanged || img.Outdated {
		t.Errorf("AppImage after new settings = %+v, want settings changed", img)
	}
	// Another target, not built yet: restarting would not apply it.
	target := changed
	target.Target = "prod"
	if _, err := l.SaveApp(context.Background(), target); err != nil {
		t.Fatal(err)
	}
	if img, _ := l.AppImage(context.Background(), web.ID); !img.BuildChanged {
		t.Errorf("AppImage after a new target = %+v, want the build changed", img)
	}
	if _, err := l.SaveApp(context.Background(), changed); err != nil {
		t.Fatal(err)
	}
	if img, _ := l.AppImage(context.Background(), web.ID); img.BuildChanged {
		t.Errorf("AppImage after going back to the built target = %+v", img)
	}
	// A container from before the label is taken as current.
	delete(d.containers[0].Labels, apps.SettingsLabel)
	if img, _ := l.AppImage(context.Background(), web.ID); img.SettingsChanged {
		t.Errorf("AppImage without the label = %+v", img)
	}

	// Remove… of the container and the image, keeping the settings.
	d.res = docker.ProjectResources{Containers: []docker.ProjectContainer{{ID: "c1", Name: "web-app-1"}}}
	if _, err := l.RemoveApp(context.Background(), web.ID, AppRemoval{ContainerIDs: []string{"c1"}, RemoveImage: true}); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Fatalf("remove: %+v", done)
	}
	if got, err := s.App(web.ID); err != nil || got.BuiltAt != 0 {
		t.Errorf("after removing the image: %+v, %v; want no build recorded", got, err)
	}
}

// A linked env file that is gone stops every run that needs compose, with
// its path; start and stop go on, and so does saving once it is unlinked.
func TestLauncherMissingEnvFile(t *testing.T) {
	d := &fakeDocker{}
	files := &fakeFiles{}
	l, _, rec := newLauncher(t, d, files)
	web := dockerApp(t, "web")
	web.ID = ""
	web.EnvFile = filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(web.EnvFile, []byte("A=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	web, err := l.SaveApp(context.Background(), web)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(web.EnvFile); err != nil {
		t.Fatal(err)
	}
	d.images = map[string][2]string{"web-app": {"sha256:one", web.ID}}
	for _, action := range []string{AppUp, AppRebuild, AppBuild, AppRunImage} {
		if _, err := l.RunApp(context.Background(), web.ID, action); !errors.Is(err, apps.ErrEnvFileMissing) || !strings.Contains(err.Error(), web.EnvFile) {
			t.Errorf("%s: err = %v, want the missing file named", action, err)
		}
	}
	d.containers = []docker.Container{appContainer("c1", "web-app-1", web.ID, "web", "exited")}
	if _, err := l.RunApp(context.Background(), web.ID, AppStart); err != nil {
		t.Fatal(err)
	}
	if done := rec.wait(t); done.Error != "" {
		t.Errorf("start: %+v", done)
	}
	unlinked := web
	unlinked.EnvFile = ""
	if _, err := l.SaveApp(context.Background(), unlinked); err != nil {
		t.Errorf("unlink a missing env file: %v", err)
	}
}

func TestLauncherDockerfiles(t *testing.T) {
	l, _, _ := newLauncher(t, &fakeDocker{}, &fakeFiles{})
	dir := t.TempDir()
	for _, f := range []string{"Dockerfile", "dev.Dockerfile"} {
		if err := os.WriteFile(filepath.Join(dir, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := l.Dockerfiles(dir, filepath.Join(dir, "dev.Dockerfile"))
	if err != nil || len(got.Files) != 2 || got.Files[1].Rel != "dev.Dockerfile" {
		t.Errorf("Dockerfiles = %+v, %v", got, err)
	}
}

// Delete all scenarios removes exactly the listed ones in one write, and
// nothing while a run of the project goes or when the list is stale.
func TestLauncherDeleteScenarios(t *testing.T) {
	c := &fakeCompose{services: shop, block: true, started: make(chan struct{})}
	l, s, rec := newLauncherWith(t, &fakeDocker{}, &fakeFiles{}, c)
	var ids []string
	for _, name := range []string{"a", "b"} {
		sc, err := s.Save(Scenario{Name: name, Project: project(t, "shop"), Services: []string{"auth"}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, sc.ID)
	}
	other, err := s.Save(Scenario{Name: "c", Project: project(t, "blog"), Services: []string{"x"}})
	if err != nil {
		t.Fatal(err)
	}
	sc, _ := s.Get(ids[0])
	run, err := l.runner.Up(sc)
	if err != nil {
		t.Fatal(err)
	}
	<-c.started
	if err := l.DeleteScenarios("shop", ids); err == nil || !strings.Contains(err.Error(), "a run of shop is going") {
		t.Errorf("during a run: err = %v", err)
	}
	l.runner.Cancel(run.ID)
	rec.wait(t)

	for name, bad := range map[string][]string{
		"another project's": {ids[0], other.ID},
		"gone":              {ids[0], "nope"},
		"none":              nil,
	} {
		if err := l.DeleteScenarios("shop", bad); err == nil {
			t.Errorf("%s: deleted", name)
		}
	}
	if list, _ := s.List(); len(list) != 3 {
		t.Fatalf("a refused delete removed scenarios: %+v", list)
	}
	if err := l.DeleteScenarios("shop", ids); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 1 || list[0].ID != other.ID {
		t.Errorf("after delete: %+v", list)
	}
}
