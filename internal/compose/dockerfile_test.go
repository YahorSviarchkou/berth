package compose

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDockerfilePath(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(dir, "compose.yaml")
	override := filepath.Join(dir, "compose.override.yaml")
	both := Project{Name: "fixture", WorkingDir: dir, ConfigFiles: []string{base, override}}
	baseOnly := Project{Name: "fixture", WorkingDir: dir, ConfigFiles: []string{base}}

	tests := []struct {
		name    string
		project Project
		service string
		want    string
		unknown bool
	}{
		{name: "string build", project: both, service: "string-build", want: filepath.Join(dir, "app", "Dockerfile")},
		{name: "map build", project: both, service: "map-build", want: filepath.Join(dir, "src", "docker", "Dockerfile.dev")},
		{name: "empty map build", project: both, service: "map-defaults", want: filepath.Join(dir, "Dockerfile")},
		{name: "map without context", project: both, service: "map-no-context", want: filepath.Join(dir, "Dockerfile.prod")},
		{name: "yaml anchor", project: both, service: "anchored", want: filepath.Join(dir, "shared", "build", "Dockerfile")},
		{name: "override changes dockerfile", project: both, service: "overridden", want: filepath.Join(dir, "base", "Dockerfile.override")},
		{name: "without override", project: baseOnly, service: "overridden", want: filepath.Join(dir, "base", "Dockerfile")},
		{name: "override string keeps dockerfile", project: both, service: "overridden-string", want: filepath.Join(dir, "after", "Dockerfile.custom")},
		{name: "build added by override", project: both, service: "added-by-override", want: filepath.Join(dir, "added", "Dockerfile")},
		{
			name:    "no working dir: first file's directory",
			project: Project{Name: "fixture", ConfigFiles: []string{base}},
			service: "string-build",
			want:    filepath.Join(dir, "app", "Dockerfile"),
		},
		{name: "image only", project: both, service: "image-only", unknown: true},
		{name: "missing service", project: both, service: "nope", unknown: true},
		{name: "dockerfile_inline", project: both, service: "inline", unknown: true},
		{name: "url context", project: both, service: "url-context", unknown: true},
		{name: "git context", project: both, service: "git-context", unknown: true},
		{name: "interpolated context", project: both, service: "interpolated-context", unknown: true},
		{name: "interpolated dockerfile", project: both, service: "interpolated-dockerfile", unknown: true},
		{name: "non-string dockerfile", project: both, service: "numeric-dockerfile", unknown: true},
		{name: "list build", project: both, service: "list-build", unknown: true},
		{name: "no files", project: Project{Name: "fixture", WorkingDir: dir}, service: "string-build", unknown: true},
		{
			name:    "missing file",
			project: Project{Name: "fixture", WorkingDir: dir, ConfigFiles: []string{base, filepath.Join(dir, "missing.yaml")}},
			service: "string-build",
			unknown: true,
		},
		{
			name:    "broken yaml",
			project: Project{Name: "fixture", WorkingDir: dir, ConfigFiles: []string{filepath.Join(dir, "broken.yaml")}},
			service: "app",
			unknown: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DockerfilePath(tt.project, tt.service)
			if tt.unknown {
				if !errors.Is(err, ErrUnknown) || got != "" {
					t.Fatalf("got %q, %v; want ErrUnknown", got, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Errorf("got %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

func TestDockerfilePathAbsolute(t *testing.T) {
	dir := t.TempDir()
	ctxDir := filepath.Join(dir, "ctx")
	dockerfile := filepath.Join(dir, "elsewhere", "Dockerfile")
	file := filepath.Join(dir, "compose.yaml")
	yaml := "services:\n" +
		"  abs-context:\n    build:\n      context: '" + ctxDir + "'\n" +
		"  abs-dockerfile:\n    build:\n      context: ./ctx\n      dockerfile: '" + dockerfile + "'\n"
	if err := os.WriteFile(file, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	p := Project{Name: "abs", WorkingDir: dir, ConfigFiles: []string{file}}
	tests := map[string]string{
		"abs-context":    filepath.Join(ctxDir, "Dockerfile"),
		"abs-dockerfile": dockerfile,
	}
	for service, want := range tests {
		if got, err := DockerfilePath(p, service); err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", service, got, err, want)
		}
	}
}
