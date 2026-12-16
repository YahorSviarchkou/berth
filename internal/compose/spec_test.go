package compose

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// specCLI is a fakeCLI that also records what went to stdin.
func specCLI() (*fakeCLI, *[]string) {
	f := newFakeCLI()
	var stdin []string
	f.streamIn = func(_ context.Context, dir string, args []string, in []byte, onLine func(string)) error {
		f.calls = append(f.calls, args)
		f.dirs = append(f.dirs, dir)
		stdin = append(stdin, string(in))
		for _, l := range f.lines {
			onLine(l)
		}
		if f.failOn != "" && slices.Contains(args, f.failOn) {
			return errors.New("exit status 1")
		}
		return nil
	}
	return f, &stdin
}

func TestSpecCommands(t *testing.T) {
	dir := t.TempDir()
	p := Project{Name: "web", WorkingDir: dir, ConfigFiles: []string{}}
	spec := []byte(`{"name":"web"}`)
	global := []string{"compose", "--project-name=web", "--project-directory=" + dir, "--file=-", "--ansi=never", "--progress=plain"}
	tests := []struct {
		name string
		run  func(f *fakeCLI) error
		want []string
	}{
		{"up", func(f *fakeCLI) error { return f.UpSpec(context.Background(), p, spec, false, func(string) {}) }, []string{"up", "--detach", "--build"}},
		{"rebuild", func(f *fakeCLI) error { return f.UpSpec(context.Background(), p, spec, true, func(string) {}) }, []string{"up", "--detach", "--build", "--force-recreate"}},
		{"start", func(f *fakeCLI) error { return f.StartSpec(context.Background(), p, spec, func(string) {}) }, []string{"start"}},
		{"stop", func(f *fakeCLI) error { return f.StopSpec(context.Background(), p, spec, func(string) {}) }, []string{"stop"}},
		{"down", func(f *fakeCLI) error { return f.DownSpec(context.Background(), p, spec, false, func(string) {}) }, []string{"down"}},
		{"down with the image", func(f *fakeCLI) error { return f.DownSpec(context.Background(), p, spec, true, func(string) {}) }, []string{"down", "--rmi=local"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, stdin := specCLI()
			if err := tt.run(f); err != nil {
				t.Fatal(err)
			}
			last := f.calls[len(f.calls)-1]
			if want := append(slices.Clone(global), tt.want...); !reflect.DeepEqual(last, want) {
				t.Errorf("ran %q, want %q", last, want)
			}
			if !reflect.DeepEqual(*stdin, []string{string(spec)}) || f.dirs[len(f.dirs)-1] != dir {
				t.Errorf("stdin %q in %q", *stdin, f.dirs[len(f.dirs)-1])
			}
		})
	}
}

func TestSpecFailureNamesLastLine(t *testing.T) {
	f, _ := specCLI()
	f.failOn = "up"
	f.lines = []string{" #5 ERROR: failed to solve: process did not complete", ""}
	p := Project{Name: "web", WorkingDir: t.TempDir()}
	err := f.UpSpec(context.Background(), p, []byte("x"), false, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "failed to solve") {
		t.Errorf("UpSpec error = %v", err)
	}
}

func TestSpecRefusesBadInput(t *testing.T) {
	f, _ := specCLI()
	dir := t.TempDir()
	for name, run := range map[string]func() error{
		"empty spec": func() error {
			return f.UpSpec(context.Background(), Project{Name: "web", WorkingDir: dir}, nil, false, func(string) {})
		},
		"no folder": func() error {
			return f.StopSpec(context.Background(), Project{Name: "web"}, []byte("x"), func(string) {})
		},
		"compose files": func() error { return f.StopSpec(context.Background(), testProject(t), []byte("x"), func(string) {}) },
		"bad name": func() error {
			return f.StartSpec(context.Background(), Project{Name: "-web", WorkingDir: dir}, []byte("x"), func(string) {})
		},
		"missing folder": func() error {
			return f.DownSpec(context.Background(), Project{Name: "web", WorkingDir: filepath.Join(dir, "gone")}, []byte("x"), false, func(string) {})
		},
	} {
		if err := run(); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("docker ran for bad input: %q", f.calls)
	}
}

func TestComposeFiles(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "srv", "shop")
	at := func(names ...string) func(string) bool {
		return func(p string) bool {
			return slices.Contains(names, filepath.Base(p)) && filepath.Dir(p) == dir
		}
	}
	in := func(name string) string { return filepath.Join(dir, name) }
	tests := []struct {
		name   string
		file   string
		exists func(string) bool
		want   []string
	}{
		{"default with override", "compose.yaml", at("compose.yaml", "compose.override.yaml"), []string{in("compose.yaml"), in("compose.override.yaml")}},
		{"first override wins", "docker-compose.yml", at("docker-compose.yml", "docker-compose.override.yml", "docker-compose.override.yaml"), []string{in("docker-compose.yml"), in("docker-compose.override.yml")}},
		{"not the file compose picks", "docker-compose.yml", at("compose.yaml", "docker-compose.yml", "compose.override.yaml"), []string{in("docker-compose.yml")}},
		{"other names get no override", "dev.compose.yaml", at("dev.compose.yaml", "compose.override.yaml"), []string{in("dev.compose.yaml")}},
		{"no override", "compose.yml", at("compose.yml"), []string{in("compose.yml")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := composeFiles(in(tt.file), tt.exists); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("composeFiles = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestProjectFromFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(file, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newFakeCLI()
	f.cfg = `{"name": "shop", "services": {}}`
	p, err := f.ProjectFromFile(context.Background(), file)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Project{Name: "shop", WorkingDir: dir, ConfigFiles: []string{file}}); !reflect.DeepEqual(p, want) {
		t.Errorf("ProjectFromFile = %+v, want %+v", p, want)
	}
	last := f.calls[len(f.calls)-1]
	if want := []string{"compose", "--project-directory=" + dir, "--file=" + file, "--profile=*", "--ansi=never", "config", "--format=json"}; !reflect.DeepEqual(last, want) {
		t.Errorf("ran %q, want %q", last, want)
	}

	f.cfg = `{"services": {}}`
	if _, err := f.ProjectFromFile(context.Background(), file); err == nil {
		t.Error("a config without a name gave a project")
	}
	f.failOn = "config"
	if _, err := f.ProjectFromFile(context.Background(), file); err == nil || !strings.Contains(err.Error(), "not a compose file") {
		t.Errorf("a file compose refuses: %v", err)
	}
	if _, err := f.ProjectFromFile(context.Background(), filepath.Join(dir, "gone.yaml")); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("a missing file: %v", err)
	}
	if _, err := f.ProjectFromFile(context.Background(), "compose.yaml"); err == nil {
		t.Error("a relative path gave a project")
	}
}
