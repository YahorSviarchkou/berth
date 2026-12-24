package scenarios

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
)

func openedNames(t *testing.T, s *Store) []string {
	t.Helper()
	list, err := s.OpenedProjects()
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names
}

func TestStoreKeepsOpenedProjects(t *testing.T) {
	s, path := newTestStore(t)
	shop, blog := project(t, "shop"), project(t, "blog")
	for _, p := range []compose.Project{shop, blog, shop} {
		if err := s.KeepProject(p); err != nil {
			t.Fatal(err)
		}
	}
	if got := openedNames(t, s); !reflect.DeepEqual(got, []string{"blog", "shop"}) {
		t.Errorf("opened = %v, want each once, by name", got)
	}
	// As after a restart; a change of something else keeps them.
	s = NewStore(path)
	if _, err := s.Save(Scenario{Name: "a", Project: shop, Services: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	if got := openedNames(t, NewStore(path)); !reflect.DeepEqual(got, []string{"blog", "shop"}) {
		t.Errorf("opened after a restart = %v", got)
	}

	// The same name from other files is the same compose project.
	moved := project(t, "shop")
	if err := s.KeepProject(moved); err != nil {
		t.Fatal(err)
	}
	list, _ := s.OpenedProjects()
	if len(list) != 2 || !reflect.DeepEqual(list[1], moved) {
		t.Errorf("after opening shop from other files: %+v", list)
	}
	if sc, _ := s.List(); len(sc) != 1 || !reflect.DeepEqual(sc[0].Project, shop) {
		t.Errorf("the scenario does not keep its own files: %+v", sc)
	}
	if err := s.KeepProject(compose.Project{Name: "shop"}); err == nil {
		t.Error("kept a project without a folder or files")
	}
}

// Files of 0.2.x have no opened list; reading one changes nothing in it.
func TestStoreReadsFilesWithoutOpened(t *testing.T) {
	s, path := newTestStore(t)
	web := dockerApp(t, "web")
	old, _ := json.Marshal(map[string]any{
		"version":   3,
		"scenarios": []Scenario{{ID: "x", Name: "a", Project: project(t, "shop"), Services: []string{"web"}}},
		"apps":      []apps.App{web},
	})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := openedNames(t, s); len(got) != 0 {
		t.Errorf("opened = %v", got)
	}
	if data, _ := os.ReadFile(path); string(data) != string(old) {
		t.Errorf("reading changed the file: %s", data)
	}
	if err := s.KeepProject(project(t, "blog")); err != nil {
		t.Fatal(err)
	}
	again := NewStore(path)
	if list, err := again.List(); err != nil || len(list) != 1 || list[0].ID != "x" {
		t.Errorf("scenarios = %+v, %v", list, err)
	}
	if list, err := again.Apps(); err != nil || len(list) != 1 || list[0].ID != web.ID {
		t.Errorf("apps = %+v, %v", list, err)
	}
}

// An app and an opened compose project would share a compose project name.
func TestStoreOpenedAndAppNames(t *testing.T) {
	s, _ := newTestStore(t)
	savedApp(t, s, "web")
	if err := s.KeepProject(project(t, "web")); err == nil || !strings.Contains(err.Error(), "Dockerfile app is named web") {
		t.Errorf("opened a project named as an app: err = %v", err)
	}
	if err := s.KeepProject(project(t, "shop")); err != nil {
		t.Fatal(err)
	}
	a := dockerApp(t, "shop")
	a.ID = ""
	if _, err := s.SaveApp(a); err == nil || !strings.Contains(err.Error(), "is named shop") {
		t.Errorf("saved an app named as an opened project: err = %v", err)
	}
}

func TestLauncherForgetProject(t *testing.T) {
	c := &fakeCompose{services: shop, block: true, started: make(chan struct{})}
	d := &fakeDocker{}
	l, s, rec := newLauncherWith(t, d, &fakeFiles{}, c)
	p, blog := project(t, "shop"), project(t, "blog")
	for _, p := range []compose.Project{p, blog} {
		if err := s.KeepProject(p); err != nil {
			t.Fatal(err)
		}
	}
	mine, err := s.Save(Scenario{Name: "a", Project: p, Services: []string{"auth"}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Save(Scenario{Name: "b", Project: blog, Services: []string{"x"}})
	if err != nil {
		t.Fatal(err)
	}

	run, err := l.runner.Up(mine)
	if err != nil {
		t.Fatal(err)
	}
	<-c.started
	if err := l.ForgetProject("shop", []string{mine.ID}); err == nil || !strings.Contains(err.Error(), "a run of shop is going") {
		t.Errorf("during a run: err = %v", err)
	}
	l.runner.Cancel(run.ID)
	rec.wait(t)

	for name, ids := range map[string][]string{
		"a scenario not named": nil,
		"another project's":    {mine.ID, other.ID},
		"gone":                 {"nope"},
	} {
		if err := l.ForgetProject("shop", ids); err == nil {
			t.Errorf("%s: forgotten", name)
		}
	}
	if list, _ := s.List(); len(list) != 2 || len(openedNames(t, s)) != 2 {
		t.Fatalf("a refused remove changed the store: %+v, %v", list, openedNames(t, s))
	}

	if err := l.ForgetProject("shop", []string{mine.ID}); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.List(); len(list) != 1 || list[0].ID != other.ID {
		t.Errorf("scenarios after = %+v", list)
	}
	if got := openedNames(t, s); !reflect.DeepEqual(got, []string{"blog"}) {
		t.Errorf("opened after = %v", got)
	}
	if err := l.ForgetProject("shop", nil); err == nil {
		t.Error("forgot a project twice")
	}
	if len(d.calls) != 0 {
		t.Errorf("Docker was called: %v", d.calls)
	}
}
