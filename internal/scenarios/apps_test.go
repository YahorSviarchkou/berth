package scenarios

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
)

func dockerApp(t *testing.T, name string) apps.App {
	t.Helper()
	dir := t.TempDir()
	df := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(df, []byte("FROM alpine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return apps.App{ID: "a1", Name: name, Dockerfile: df, Context: dir}
}

func TestRunApp(t *testing.T) {
	tests := []struct {
		action string
		call   string // the compose call, none for the steps
	}{
		{AppUp, "up spec web build=true recreate=false"},
		{AppRebuild, "up spec web build=true recreate=true"},
		{AppBuild, "build spec web"},
		{AppRunImage, "up spec web build=false recreate=true"},
		{AppStart, ""},
		{AppStop, ""},
		{AppRemove, ""},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			f := &fakeCompose{}
			r, rec := newRunner(t, f)
			var ran []string
			run, err := r.RunApp(dockerApp(t, "web"), AppRun{
				Action: tt.action,
				Steps:  func(context.Context, func(string)) error { ran = append(ran, "steps"); return nil },
				After:  func(context.Context, func(string)) error { ran = append(ran, "after"); return nil },
			})
			if err != nil {
				t.Fatal(err)
			}
			if run.AppID != "a1" || run.Project != "web" || run.Name != "web" || run.Action != tt.action {
				t.Errorf("Run = %+v", run)
			}
			if d := rec.wait(t); d.Error != "" {
				t.Fatalf("Done = %+v", d)
			}
			want := []string{"steps", "after"}
			if tt.call != "" {
				want = []string{"after"}
				if len(f.calls) != 1 || !strings.HasPrefix(f.calls[0], tt.call) {
					t.Errorf("calls = %q, want %q", f.calls, tt.call)
				}
			} else if len(f.calls) != 0 {
				t.Errorf("%s ran compose: %q", tt.action, f.calls)
			}
			if !reflect.DeepEqual(ran, want) {
				t.Errorf("ran %q, want %q", ran, want)
			}
		})
	}
}

func TestRunAppErrors(t *testing.T) {
	f := &fakeCompose{upErr: errors.New("docker compose up: failed to solve")}
	r, rec := newRunner(t, f)
	afterRan := false
	after := func(context.Context, func(string)) error { afterRan = true; return nil }
	if _, err := r.RunApp(dockerApp(t, "web"), AppRun{Action: AppUp, After: after}); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.Error != "docker compose up: failed to solve" || afterRan {
		t.Errorf("Done = %+v, After ran: %v", d, afterRan)
	}

	f = &fakeCompose{}
	r, rec = newRunner(t, f)
	steps := func(context.Context, func(string)) error { return nil }
	if _, err := r.RunApp(dockerApp(t, "web"), AppRun{Action: AppStop, Steps: steps, After: func(context.Context, func(string)) error {
		return errors.New("forget web: disk full")
	}}); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.Error != "forget web: disk full" {
		t.Errorf("Done = %+v, want After's error", d)
	}
	if _, err := r.RunApp(dockerApp(t, "web"), AppRun{Action: AppStop}); err == nil {
		t.Error("a stop without steps started")
	}

	// A Dockerfile that is gone fails before compose runs.
	a := dockerApp(t, "web")
	a.Dockerfile = filepath.Join(a.Context, "gone")
	if _, err := r.RunApp(a, AppRun{Action: AppRebuild}); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); !strings.Contains(d.Error, "dockerfile not found") || len(f.calls) != 0 {
		t.Errorf("Done = %+v, calls %q", d, f.calls)
	}

	if _, err := r.RunApp(dockerApp(t, "web"), AppRun{Action: "explode"}); err == nil {
		t.Error("an unknown action started")
	}
	if _, err := r.RunApp(dockerApp(t, "Web"), AppRun{Action: AppUp}); err == nil {
		t.Error("an invalid app started")
	}
}

func TestRunAppSharesTheProjectLock(t *testing.T) {
	f := &fakeCompose{services: shop, block: true, started: make(chan struct{})}
	r, rec := newRunner(t, f)
	sc := scenario(t, []string{"auth"}, false)
	run, err := r.Up(sc)
	if err != nil {
		t.Fatal(err)
	}
	<-f.started
	if _, err := r.RunApp(dockerApp(t, "shop"), AppRun{Action: AppUp}); err == nil {
		t.Error("an app run started while its project was busy")
	}
	r.Cancel(run.ID)
	rec.wait(t)
}

// A build of an app blocks a run of the same app under another name: a
// rename must not build beside the old build.
func TestRunAppKeyedByID(t *testing.T) {
	f := &fakeCompose{block: true, started: make(chan struct{})}
	r, rec := newRunner(t, f)
	web := dockerApp(t, "web")
	run, err := r.RunApp(web, AppRun{Action: AppUp})
	if err != nil {
		t.Fatal(err)
	}
	<-f.started
	if !r.AppBusy(web.ID) || r.AppBusy("other") || r.AppBusy("") {
		t.Errorf("AppBusy: %v for the app, %v for another", r.AppBusy(web.ID), r.AppBusy("other"))
	}
	renamed := web
	renamed.Name = "shop"
	if _, err := r.RunApp(renamed, AppRun{Action: AppUp}); err == nil || !strings.Contains(err.Error(), "web is busy") {
		t.Errorf("a run under the new name: err = %v", err)
	}
	r.Cancel(run.ID)
	rec.wait(t)
	if r.AppBusy(web.ID) {
		t.Error("the app is busy after its run ended")
	}
}

// An early version 2 file kept compose projects opened with Open…; they
// are ignored, and the next write drops them.
func TestStoreDropsOpenedProjects(t *testing.T) {
	s, path := newTestStore(t)
	old, _ := json.Marshal(map[string]any{
		"version":   2,
		"scenarios": []Scenario{},
		"projects":  []compose.Project{project(t, "shop")},
		"apps":      []apps.App{},
	})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(); err != nil || len(list) != 0 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if _, err := s.Save(Scenario{Name: "a", Project: project(t, "blog"), Services: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f map[string]json.RawMessage
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if _, ok := f["projects"]; ok || string(f["version"]) != strconv.Itoa(fileVersion) {
		t.Errorf("written file = %s", data)
	}
}

func TestStoreApps(t *testing.T) {
	s, path := newTestStore(t)
	web := dockerApp(t, "web")
	web.ID = ""
	web.BuiltAt = 42
	saved, err := s.SaveApp(web)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID != "id1" || saved.BuiltAt != 0 || saved.Restart != "no" {
		t.Errorf("SaveApp = %+v", saved)
	}

	at := time.UnixMilli(1_700_000_000_000)
	// A build of settings that changed meanwhile is not recorded.
	older := saved
	older.Ports = []apps.Port{{Host: "1", Container: "1", Protocol: "tcp"}}
	if err := s.MarkBuilt(saved.ID, at, older); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.App(saved.ID); got.BuiltAt != 0 {
		t.Errorf("a build of other settings was recorded: %+v", got)
	}
	if err := s.MarkBuilt(saved.ID, at, saved); err != nil {
		t.Fatal(err)
	}
	// The form's copy does not know the build time; saving keeps it.
	saved.Restart = "always"
	again, err := s.SaveApp(saved)
	if err != nil {
		t.Fatal(err)
	}
	if again.BuiltAt != at.UnixMilli() || again.Restart != "always" {
		t.Errorf("after edit: %+v", again)
	}
	// A rename is a new project: nothing of it was built.
	again.Name = "web2"
	if renamed, err := s.SaveApp(again); err != nil || renamed.BuiltAt != 0 {
		t.Errorf("after rename: %+v, %v", renamed, err)
	}

	got, err := NewStore(path).App(saved.ID)
	if err != nil || got.Name != "web2" {
		t.Errorf("App = %+v, %v", got, err)
	}
	if _, err := s.App("nope"); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("App(nope) = %v", err)
	}
	if err := s.MarkBuilt("nope", at, saved); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("MarkBuilt(nope) = %v", err)
	}
	unknown := dockerApp(t, "x")
	unknown.ID = "nope"
	if _, err := s.SaveApp(unknown); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("SaveApp of an unknown ID = %v", err)
	}

	if err := s.DeleteApp(saved.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := s.Apps(); len(list) != 0 {
		t.Errorf("after delete: %+v", list)
	}
	if err := s.DeleteApp(saved.ID); !errors.Is(err, apps.ErrNotFound) {
		t.Errorf("second delete = %v", err)
	}
}

// Saving other build settings after a build makes the build stale, and
// going back to them does not; a change of the run settings never does.
func TestStoreBuildStamp(t *testing.T) {
	stale := func(t *testing.T, s *Store, id string) bool {
		t.Helper()
		a, err := s.App(id)
		if err != nil {
			t.Fatal(err)
		}
		return apps.BuildChanged(a)
	}
	for name, legacy := range map[string]bool{"built now": false, "built by 0.2.5": true} {
		t.Run(name, func(t *testing.T) {
			s, path := newTestStore(t)
			web := dockerApp(t, "web")
			web.ID = ""
			web, err := s.SaveApp(web)
			if err != nil {
				t.Fatal(err)
			}
			if err := s.MarkBuilt(web.ID, time.UnixMilli(1_700_000_000_000), web); err != nil {
				t.Fatal(err)
			}
			if legacy {
				// The file as 0.2.5 wrote it: without the stamp.
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				var f map[string]any
				if err := json.Unmarshal(data, &f); err != nil {
					t.Fatal(err)
				}
				delete(f["apps"].([]any)[0].(map[string]any), "buildStamp")
				data, _ = json.Marshal(f)
				if err := os.WriteFile(path, data, 0o600); err != nil {
					t.Fatal(err)
				}
				s = NewStore(path)
			}
			if stale(t, s, web.ID) {
				t.Error("stale right after the build")
			}
			save := func(change func(*apps.App)) {
				t.Helper()
				a := web
				change(&a)
				if _, err := s.SaveApp(a); err != nil {
					t.Fatal(err)
				}
			}
			save(func(a *apps.App) { a.Restart = "always" })
			if stale(t, s, web.ID) {
				t.Error("stale after a change of the restart policy")
			}
			save(func(a *apps.App) { a.Target = "prod" })
			if !stale(t, s, web.ID) {
				t.Error("not stale after a change of the target")
			}
			save(func(a *apps.App) {})
			if stale(t, s, web.ID) {
				t.Error("stale after going back to the built target")
			}
			// A new build of the new settings is current.
			save(func(a *apps.App) { a.Target = "prod" })
			prod, _ := s.App(web.ID)
			if err := s.MarkBuilt(web.ID, time.UnixMilli(1_700_000_000_001), prod); err != nil {
				t.Fatal(err)
			}
			if stale(t, s, web.ID) {
				t.Error("stale after building the new target")
			}
		})
	}
}

func TestStoreAppNames(t *testing.T) {
	s, _ := newTestStore(t)
	if _, err := s.Save(Scenario{Name: "a", Project: project(t, "blog"), Services: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	web := dockerApp(t, "web")
	web.ID = ""
	if _, err := s.SaveApp(web); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"blog", "web"} {
		a := dockerApp(t, name)
		a.ID = ""
		if _, err := s.SaveApp(a); err == nil {
			t.Errorf("an app took the name %s", name)
		}
	}
	if _, err := s.Save(Scenario{Name: "b", Project: project(t, "web"), Services: []string{"x"}}); err == nil {
		t.Error("a scenario took an app's name for its project")
	}
}

// A version 1 file has no apps; it is read as it is and written as the
// current version on the next change.
func TestStoreMigratesVersion1(t *testing.T) {
	s, path := newTestStore(t)
	shop := project(t, "shop")
	v1, _ := json.Marshal(map[string]any{"version": 1, "scenarios": []Scenario{{ID: "x", Name: "a", Project: shop, Services: []string{"web"}}}})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, v1, 0o600); err != nil {
		t.Fatal(err)
	}
	if list, err := s.List(); err != nil || len(list) != 1 {
		t.Fatalf("List = %+v, %v", list, err)
	}
	if list, err := s.Apps(); err != nil || len(list) != 0 {
		t.Fatalf("Apps = %+v, %v", list, err)
	}
	if _, err := s.Save(Scenario{Name: "b", Project: shop, Services: []string{"db"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Version != fileVersion || len(f.Scenarios) != 2 || f.Apps == nil {
		t.Errorf("written file = %s", data)
	}
}

// Both lists are fixed when both are broken: fixing the scenarios must not
// skip the apps.
func TestStoreFixesAppIDs(t *testing.T) {
	s, path := newTestStore(t)
	a := dockerApp(t, "web")
	b := dockerApp(t, "api")
	a.ID, b.ID = "", ""
	shop := project(t, "shop")
	scs := []Scenario{{ID: "s", Name: "a", Project: shop, Services: []string{"x"}}, {ID: "s", Name: "b", Project: shop, Services: []string{"x"}}}
	data, _ := json.Marshal(file{Version: 2, Scenarios: scs, Apps: []apps.App{a, b}})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := s.Apps()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID == "" || list[0].ID == list[1].ID {
		t.Errorf("Apps = %+v", list)
	}
	got, err := s.List()
	if err != nil || len(got) != 2 || got[0].ID == got[1].ID {
		t.Errorf("List = %+v, %v", got, err)
	}
}

// Before version 3 an app's envFile said whether to pass the .env next to
// the Dockerfile; read, it becomes that path, and the next write is
// version 3. A version 2 file is still read as it is.
func TestStoreMigratesEnvFileFlag(t *testing.T) {
	s, path := newTestStore(t)
	on := dockerApp(t, "web")
	off := dockerApp(t, "api")
	off.ID = "a2"
	v2 := []map[string]any{}
	for _, a := range []struct {
		app  apps.App
		flag bool
	}{{on, true}, {off, false}} {
		data, _ := json.Marshal(a.app)
		var m map[string]any
		_ = json.Unmarshal(data, &m)
		m["envFile"] = a.flag
		v2 = append(v2, m)
	}
	data, _ := json.Marshal(map[string]any{"version": 2, "scenarios": []Scenario{}, "apps": v2})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := s.App(on.ID)
	if want := filepath.Join(filepath.Dir(on.Dockerfile), ".env"); err != nil || got.EnvFile != want {
		t.Errorf("app with the flag on = %+v, %v; want env file %s", got, err, want)
	}
	if got, err := s.App(off.ID); err != nil || got.EnvFile != "" {
		t.Errorf("app with the flag off = %+v, %v", got, err)
	}
	// Read only: the file stays as it was.
	if after, _ := os.ReadFile(path); string(after) != string(data) {
		t.Errorf("reading wrote the file: %s", after)
	}
	if err := s.MarkBuilt(on.ID, time.UnixMilli(1), got); err != nil {
		t.Fatal(err)
	}
	written, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Version int              `json:"version"`
		Apps    []map[string]any `json:"apps"`
	}
	if err := json.Unmarshal(written, &f); err != nil {
		t.Fatal(err)
	}
	_, flag := f.Apps[0]["envFile"]
	if f.Version != 3 || f.Apps[0]["envFilePath"] != got.EnvFile || f.Apps[1]["envFilePath"] != "" || flag {
		t.Errorf("written file = %s", written)
	}
	// And read back by a new store.
	if again, err := NewStore(path).App(on.ID); err != nil || again.EnvFile != got.EnvFile {
		t.Errorf("read back = %+v, %v", again, err)
	}
}

// The store types of Berth 0.2.1, as they were: it must still decode a
// file this Berth writes, so that it reaches its version check and says
// "newer Berth" instead of "damaged", which could make a user delete it.
type (
	berth021Project struct {
		Name        string   `json:"name"`
		WorkingDir  string   `json:"workingDir"`
		ConfigFiles []string `json:"configFiles"`
	}
	berth021Scenario struct {
		ID         string          `json:"id"`
		Name       string          `json:"name"`
		Project    berth021Project `json:"project"`
		Services   []string        `json:"services"`
		StopOthers bool            `json:"stopOthers"`
	}
	berth021KeyValue struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	berth021App struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Dockerfile string `json:"dockerfile"`
		Context    string `json:"context"`
		Ports      []struct {
			Host      string `json:"host"`
			Container string `json:"container"`
			Protocol  string `json:"protocol"`
		} `json:"ports"`
		PublishAll bool               `json:"publishAll"`
		Env        []berth021KeyValue `json:"env"`
		EnvFile    bool               `json:"envFile"`
		Volumes    []struct {
			Kind     string `json:"kind"`
			Source   string `json:"source"`
			Target   string `json:"target"`
			ReadOnly bool   `json:"readOnly"`
		} `json:"volumes"`
		BuildArgs []berth021KeyValue `json:"buildArgs"`
		Target    string             `json:"target"`
		Restart   string             `json:"restart"`
		BuiltAt   int64              `json:"builtAt"`
	}
	berth021File struct {
		Version   int                `json:"version"`
		Scenarios []berth021Scenario `json:"scenarios"`
		Apps      []berth021App      `json:"apps"`
	}
)

func TestStoreFileDecodesInBerth021(t *testing.T) {
	s, path := newTestStore(t)
	with := dockerApp(t, "web")
	with.EnvFile = filepath.Join(filepath.Dir(with.Dockerfile), "prod.env")
	with.ID = ""
	without := dockerApp(t, "api")
	without.ID = ""
	for _, a := range []apps.App{with, without} {
		if _, err := s.SaveApp(a); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Save(Scenario{Name: "a", Project: project(t, "shop"), Services: []string{"auth"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var old berth021File
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatalf("0.2.1 calls the file damaged: %v\n%s", err, data)
	}
	if old.Version <= 2 || len(old.Apps) != 2 || len(old.Scenarios) != 1 {
		t.Errorf("0.2.1 would not stop at its version check: %+v", old)
	}
}
