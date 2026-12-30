package scenarios

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
)

func TestMissingFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(file, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone")
	other := filepath.Join(dir, "other.yaml")
	c := NewFileCheck()
	got := c.MissingFiles([]compose.Project{
		{Name: "whole", WorkingDir: dir, ConfigFiles: []string{file}},
		{Name: "no-folder", WorkingDir: gone, ConfigFiles: []string{filepath.Join(gone, "compose.yaml")}},
		{Name: "no-file", WorkingDir: dir, ConfigFiles: []string{file, other}},
		{Name: "file-as-folder", WorkingDir: file},
	})
	want := []string{"", "project folder not found: " + gone, "compose file not found: " + other, "project folder not found: " + file}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("MissingFiles = %q, want %q", got, want)
	}

	// Asked again it looks again.
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := c.MissingFiles([]compose.Project{{Name: "no-file", WorkingDir: dir, ConfigFiles: []string{file, other}}}); got[0] != "" {
		t.Errorf("after the file came back: %q", got[0])
	}
}

func TestMissingFilesHungMount(t *testing.T) {
	c := NewFileCheck()
	c.budget = 20 * time.Millisecond
	hang := make(chan struct{})
	defer close(hang)
	started := make(chan string, 4)
	c.check = func(p compose.Project) error {
		started <- p.Name
		if p.Name == "hung" {
			<-hang
			return nil
		}
		return p.CheckFiles()
	}
	gone := filepath.Join(t.TempDir(), "gone")
	ps := []compose.Project{{Name: "hung", WorkingDir: "/mnt/hung"}, {Name: "gone", WorkingDir: gone}}
	// The hung one comes first and must not hide the answer of the other.
	if got := c.MissingFiles(ps); got[0] != "" || got[1] != "project folder not found: "+gone {
		t.Errorf("MissingFiles = %q", got)
	}
	// The hung check still runs: asking again starts no second one.
	c.MissingFiles(ps[:1])
	n := 0
	for len(started) > 0 {
		if <-started == "hung" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d checks of the hung folder, want 1", n)
	}
}

func TestAppViewsMissing(t *testing.T) {
	dir := t.TempDir()
	dockerfile := filepath.Join(dir, "Dockerfile")
	if err := os.WriteFile(dockerfile, []byte("FROM scratch\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := NewStore(filepath.Join(t.TempDir(), "scenarios.json"))
	if _, err := s.SaveApp(apps.App{Name: "web", Dockerfile: dockerfile, Context: dir}); err != nil {
		t.Fatal(err)
	}
	missing := func() string {
		t.Helper()
		views, err := AppViews(s)
		if err != nil || len(views) != 1 {
			t.Fatalf("AppViews = %+v, %v", views, err)
		}
		return views[0].Missing
	}
	if got := missing(); got != "" {
		t.Errorf("with its files there: Missing = %q", got)
	}
	if err := os.Remove(dockerfile); err != nil {
		t.Fatal(err)
	}
	if got, want := missing(), "dockerfile not found: "+dockerfile; got != want {
		t.Errorf("Missing = %q, want %q", got, want)
	}
}
