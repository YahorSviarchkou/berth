package compose

import (
	"path/filepath"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

func TestImageSource(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	projects := map[string]Project{
		"fixture": {Name: "fixture", WorkingDir: dir, ConfigFiles: []string{filepath.Join(dir, "compose.yaml")}},
	}
	composeLabels := func(project, service string) map[string]string {
		return map[string]string{labelProject: project, labelService: service}
	}
	tests := []struct {
		name string
		img  docker.Image
		want Source
	}{
		{
			name: "official image",
			img:  docker.Image{RepoDigests: []string{"postgres@sha256:abc", "postgres@sha256:def"}},
			want: Source{Kind: "registry", Registry: "docker.io/library/postgres"},
		},
		{
			name: "docker hub user image",
			img:  docker.Image{RepoDigests: []string{"dpage/pgadmin4@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "docker.io/dpage/pgadmin4"},
		},
		{
			name: "other registry",
			img:  docker.Image{RepoDigests: []string{"ghcr.io/x/y@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "ghcr.io/x/y"},
		},
		{
			name: "registry with port",
			img:  docker.Image{RepoDigests: []string{"localhost:5000/app@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "localhost:5000/app"},
		},
		{
			name: "explicit docker hub",
			img:  docker.Image{RepoDigests: []string{"index.docker.io/redis@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "docker.io/library/redis"},
		},
		{
			name: "digest wins over compose labels",
			img:  docker.Image{RepoDigests: []string{"redis@sha256:abc"}, Labels: composeLabels("fixture", "string-build")},
			want: Source{Kind: "registry", Registry: "docker.io/library/redis"},
		},
		{
			name: "built by compose",
			img:  docker.Image{Labels: composeLabels("fixture", "string-build")},
			want: Source{Kind: "compose", Path: filepath.Join(dir, "app", "Dockerfile")},
		},
		{
			name: "built by compose, path unknown",
			img:  docker.Image{Labels: composeLabels("fixture", "inline")},
			want: Source{Kind: "compose"},
		},
		{
			name: "built by compose, project not running",
			img:  docker.Image{Labels: composeLabels("gone", "app")},
			want: Source{Kind: "compose"},
		},
		{
			name: "oci source label",
			img:  docker.Image{Labels: map[string]string{labelOCISource: "https://github.com/x/y"}},
			want: Source{Kind: "label", Path: "https://github.com/x/y"},
		},
		{
			name: "project label without service",
			img:  docker.Image{Labels: map[string]string{labelProject: "fixture", labelOCISource: "https://github.com/x/y"}},
			want: Source{Kind: "label", Path: "https://github.com/x/y"},
		},
		{
			name: "local build",
			img:  docker.Image{},
			want: Source{Kind: "local"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ImageSource(tt.img, projects); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}
