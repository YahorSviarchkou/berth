package scenarios

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

func project(t *testing.T, name string) compose.Project {
	t.Helper()
	dir := t.TempDir()
	return compose.Project{Name: name, WorkingDir: dir, ConfigFiles: []string{filepath.Join(dir, "compose.yaml")}}
}

func newTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "berth", "scenarios.json")
	s := NewStore(path)
	n := 0
	s.newID = func() string {
		n++
		return fmt.Sprintf("id%d", n)
	}
	return s, path
}

func TestStoreSaveListDelete(t *testing.T) {
	s, path := newTestStore(t)
	shop := project(t, "shop")

	list, err := s.List()
	if err != nil || len(list) != 0 {
		t.Fatalf("List of a new store = %v, %v", list, err)
	}

	auth, err := s.Save(Scenario{Name: "  Auth ", Project: shop, Services: []string{"redis", "auth", "postgres", "auth", ""}})
	if err != nil {
		t.Fatal(err)
	}
	want := Scenario{ID: "id1", Name: "Auth", Project: shop, Services: []string{"auth", "postgres", "redis"}}
	if !reflect.DeepEqual(auth, want) {
		t.Errorf("Save = %+v, want %+v", auth, want)
	}
	if _, err := s.Save(Scenario{Name: "billing", Project: project(t, "billing"), Services: []string{"api"}, StopOthers: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(Scenario{Name: "admin", Project: shop, Services: []string{"web"}}); err != nil {
		t.Fatal(err)
	}

	// A second store reads what the first wrote.
	list, err = NewStore(path).List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, sc := range list {
		names = append(names, sc.Project.Name+"/"+sc.Name)
	}
	if want := []string{"billing/billing", "shop/admin", "shop/Auth"}; !reflect.DeepEqual(names, want) {
		t.Errorf("List order = %v, want %v", names, want)
	}
	if !list[0].StopOthers {
		t.Error("StopOthers was not kept")
	}

	auth.Services = []string{"auth"}
	if _, err := s.Save(auth); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get("id1"); !reflect.DeepEqual(got.Services, []string{"auth"}) {
		t.Errorf("after update Get = %+v", got)
	}

	if err := s.Delete("id1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("id1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
	if err := s.Delete("id1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Delete twice = %v, want ErrNotFound", err)
	}
	if _, err := s.Save(Scenario{ID: "nope", Name: "x", Project: shop, Services: []string{"a"}}); !errors.Is(err, ErrNotFound) {
		t.Errorf("Save of an unknown ID = %v, want ErrNotFound", err)
	}
}

func TestStoreFile(t *testing.T) {
	s, path := newTestStore(t)
	if _, err := s.Save(Scenario{Name: "auth", Project: project(t, "shop"), Services: []string{"auth"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"version": 2`, `"stopOthers": false`, `"workingDir"`, `"configFiles"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("file misses %s:\n%s", want, data)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Errorf("folder holds %d entries, want only the file (no temp files left)", len(entries))
	}
	// Windows reports other mode bits; CI on Ubuntu checks them.
	if filepath.Separator == '/' {
		for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			fi, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != want {
				t.Errorf("mode of %s = %v, want %v", p, fi.Mode().Perm(), want)
			}
		}
	}
}

func TestStoreDamagedFile(t *testing.T) {
	for name, content := range map[string]string{
		"broken JSON":  `{"version": 1, "scenarios": [`,
		"newer format": `{"version": 99, "scenarios": []}`,
	} {
		t.Run(name, func(t *testing.T) {
			s, path := newTestStore(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.List(); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("List = %v, want an error naming the file", err)
			}
			if _, err := s.Save(Scenario{Name: "a", Project: project(t, "shop"), Services: []string{"a"}}); err == nil {
				t.Error("Save over a damaged file: no error")
			}
			if data, _ := os.ReadFile(path); string(data) != content {
				t.Errorf("the damaged file was overwritten: %s", data)
			}

			// Fixed by hand: read again without a restart.
			if err := os.WriteFile(path, []byte(`{"version": 1, "scenarios": []}`), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := s.List(); err != nil {
				t.Errorf("List after the fix = %v", err)
			}
		})
	}
}

func TestStoreValidation(t *testing.T) {
	s, _ := newTestStore(t)
	shop := project(t, "shop")
	if _, err := s.Save(Scenario{Name: "Auth", Project: shop, Services: []string{"auth"}}); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		sc   Scenario
	}{
		{"empty name", Scenario{Name: "  ", Project: shop, Services: []string{"auth"}}},
		{"no services", Scenario{Name: "x", Project: shop, Services: []string{" "}}},
		{"option as service", Scenario{Name: "x", Project: shop, Services: []string{"--build"}}},
		{"same name in the project", Scenario{Name: "auth", Project: shop, Services: []string{"auth"}}},
		{"bad project", Scenario{Name: "x", Project: compose.Project{Name: "shop"}, Services: []string{"auth"}}},
	}
	for _, tt := range tests {
		if _, err := s.Save(tt.sc); err == nil {
			t.Errorf("%s: Save accepted %+v", tt.name, tt.sc)
		}
	}
	// The same name in another project is fine.
	if _, err := s.Save(Scenario{Name: "auth", Project: project(t, "billing"), Services: []string{"auth"}}); err != nil {
		t.Errorf("same name in another project: %v", err)
	}
}

func TestStoreWithoutPath(t *testing.T) {
	s := NewStore("")
	if _, err := s.List(); err == nil {
		t.Error("List without a path: no error")
	}
}

func TestStoreKeepsHandEdits(t *testing.T) {
	s, path := newTestStore(t)
	shop := project(t, "shop")
	if _, err := s.Save(Scenario{Name: "a", Project: shop, Services: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	// Someone adds a scenario by hand while Berth runs.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	f.Scenarios = append(f.Scenarios, Scenario{ID: "hand", Name: "by hand", Project: shop, Services: []string{"b"}})
	edited, _ := json.Marshal(f)
	if err := os.WriteFile(path, edited, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Save(Scenario{Name: "c", Project: shop, Services: []string{"c"}}); err != nil {
		t.Fatal(err)
	}
	list, err := NewStore(path).List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, sc := range list {
		names = append(names, sc.Name)
	}
	if want := []string{"a", "by hand", "c"}; !reflect.DeepEqual(names, want) {
		t.Errorf("after a hand edit and a Save: %v, want %v", names, want)
	}
}

func TestStoreFixesIDs(t *testing.T) {
	s, path := newTestStore(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	dir := filepath.ToSlash(t.TempDir())
	content := fmt.Sprintf(`{"version": 1, "scenarios": [
	  {"id": "", "name": "a", "project": {"name": "shop", "workingDir": %[1]q}, "services": ["a"]},
	  {"id": "x", "name": "b", "project": {"name": "shop", "workingDir": %[1]q}, "services": ["b"]},
	  {"id": "x", "name": "c", "project": {"name": "shop", "workingDir": %[1]q}, "services": ["c"]}
	]}`, dir)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ids := func() []string {
		t.Helper()
		list, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, sc := range list {
			out = append(out, sc.ID)
		}
		return out
	}
	first := ids()
	seen := map[string]bool{}
	for _, id := range first {
		if id == "" || seen[id] {
			t.Fatalf("IDs after load = %q, want unique and set", first)
		}
		seen[id] = true
	}
	// Stable until the file changes, so the UI can act on them.
	if again := ids(); !reflect.DeepEqual(again, first) {
		t.Errorf("IDs changed between calls: %q then %q", first, again)
	}
	if _, err := s.Get(first[0]); err != nil {
		t.Errorf("Get of a repaired ID: %v", err)
	}
	// Written back at once: a new Store, as after a restart, reads them.
	{
		list, err := NewStore(path).List()
		if err != nil {
			t.Fatal(err)
		}
		for _, sc := range list {
			if !seen[sc.ID] {
				t.Errorf("ID %q of %s after a restart, want one of the repaired %q", sc.ID, sc.Name, first)
			}
		}
	}
	// The next write keeps them too.
	if _, err := s.Save(Scenario{Name: "d", Project: project(t, "shop"), Services: []string{"d"}}); err != nil {
		t.Fatal(err)
	}
	list, err := NewStore(path).List()
	if err != nil {
		t.Fatal(err)
	}
	for _, sc := range list[:3] {
		if !seen[sc.ID] {
			t.Errorf("written ID %q of %s was not the repaired one %q", sc.ID, sc.Name, first)
		}
	}
}
