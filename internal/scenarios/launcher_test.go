package scenarios

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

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
	calls  []string
}

func (f *fakeDocker) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeDocker) Containers(context.Context) ([]docker.Container, error) {
	return f.containers, nil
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
	return nil
}

func (f *fakeDocker) LabelledImage(_ context.Context, ref, key, value string) (string, error) {
	img, ok := f.images[ref]
	if !ok || key != apps.Label || img[1] != value {
		return "", nil
	}
	return img[0], nil
}

func (f *fakeDocker) RemoveImage(_ context.Context, id string) error {
	f.record("rmi " + id)
	return nil
}

func (f *fakeDocker) Start(_ context.Context, id string) error {
	f.record("start " + id)
	return nil
}

func (f *fakeDocker) Stop(_ context.Context, id string) error {
	f.record("stop " + id)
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

func appContainer(id, name, app, project, state string, ports ...docker.Port) docker.Container {
	labels := map[string]string{compose.LabelProject: project}
	if app != "" {
		labels[apps.Label] = app
	}
	return docker.Container{ID: id, Name: name, State: state, Labels: labels, Ports: ports}
}

func newLauncher(t *testing.T, d *fakeDocker, files *fakeFiles) (*Launcher, *Store, *recorder) {
	t.Helper()
	s, _ := newTestStore(t)
	r, rec := newRunner(t, &fakeCompose{})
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
	d.containers = nil
	if got, err := l.SaveApp(context.Background(), renamed); err != nil || got.Name != "shop" {
		t.Errorf("rename without containers = %+v, %v", got, err)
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
	a.EnvFile = true
	if _, err := l.SaveApp(context.Background(), a); err == nil || !strings.Contains(err.Error(), ".env file not found") {
		t.Errorf("missing .env: err = %v", err)
	}
	if err := os.WriteFile(a.EnvFilePath(), []byte("X=$"), 0o600); err != nil {
		t.Fatal(err)
	}
	files.checkErr = errors.New("docker compose config: invalid template")
	_, err := l.SaveApp(context.Background(), a)
	if err == nil || !strings.Contains(err.Error(), "compose cannot use "+a.EnvFilePath()) || !strings.Contains(err.Error(), "invalid template") {
		t.Errorf("bad .env: err = %v", err)
	}
	files.checkErr = nil
	if _, err := l.SaveApp(context.Background(), a); err != nil || files.checked != 2 {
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
	}
	got, err := l.CheckPorts(context.Background(), web.ID, ports)
	if err != nil {
		t.Fatal(err)
	}
	want := []apps.PortWarning{{Port: "5432/tcp", Text: "Port 5432 is published by db-1"}}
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
	}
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
	d.res = docker.ProjectResources{
		Containers: []docker.ProjectContainer{{ID: "c1", Name: "web-app-1"}, {ID: "c9", Name: "web-stranger-1"}},
		Networks:   []docker.ProjectNetwork{{ID: "n1", Name: "web_default"}},
		Volumes:    []docker.ProjectVolume{{Name: "web-data"}, {Name: "web_cache"}, {Name: strings.Repeat("a", 64), Anonymous: true}},
	}
	d.images = map[string][2]string{"web-app": {"sha256:img", web.ID}}

	res, err := l.AppResources(context.Background(), web.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Containers) != 1 || res.Containers[0].ID != "c1" || res.Image != "web-app" || res.ImageID != "sha256:img" {
		t.Errorf("AppResources = %+v", res)
	}
	if names := []string{res.Volumes[0].Name, res.Volumes[1].Name}; len(res.Volumes) != 2 || !slices.Contains(names, "web-data") {
		t.Errorf("volumes = %+v, want web-data and the anonymous one", res.Volumes)
	}

	// Anything the app does not own is refused before anything is removed.
	for _, sel := range []AppRemoval{
		{ContainerIDs: []string{"c9"}},
		{NetworkIDs: []string{"n2"}},
		{VolumeNames: []string{"web_cache"}},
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
	if want := []string{"remove c1 | n1 | web-data", "rmi sha256:img"}; !reflect.DeepEqual(d.calls, want) {
		t.Errorf("calls = %q, want %q", d.calls, want)
	}
	if _, err := s.App(web.ID); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("the app was not forgotten: %v", err)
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
