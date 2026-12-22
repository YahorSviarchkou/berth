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
	appDockerfile := filepath.Join(dir, "shop", "Dockerfile")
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
			want: Source{Kind: "registry", Registry: "docker.io/library/postgres", Host: "docker.io"},
		},
		{
			name: "docker hub user image",
			img:  docker.Image{RepoDigests: []string{"dpage/pgadmin4@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "docker.io/dpage/pgadmin4", Host: "docker.io"},
		},
		{
			name: "other registry",
			img:  docker.Image{RepoDigests: []string{"ghcr.io/x/y@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "ghcr.io/x/y", Host: "ghcr.io"},
		},
		{
			name: "registry with port",
			img:  docker.Image{RepoDigests: []string{"localhost:5000/app@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "localhost:5000/app", Host: "localhost:5000"},
		},
		{
			name: "explicit docker hub",
			img:  docker.Image{RepoDigests: []string{"index.docker.io/redis@sha256:abc"}},
			want: Source{Kind: "registry", Registry: "docker.io/library/redis", Host: "docker.io"},
		},
		{
			name: "digest wins over compose labels",
			img:  docker.Image{RepoDigests: []string{"redis@sha256:abc"}, Labels: composeLabels("fixture", "string-build")},
			want: Source{Kind: "registry", Registry: "docker.io/library/redis", Host: "docker.io"},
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
			// A Dockerfile app's spec comes on stdin: no compose file to read.
			name: "built by compose for a dockerfile app",
			img: docker.Image{Labels: map[string]string{
				labelProject: "shop", labelService: "app", labelApp: "id1", LabelAppDockerfile: appDockerfile,
			}},
			want: Source{Kind: "compose", Path: appDockerfile},
		},
		{
			name: "dockerfile app label wins over the compose files",
			img: docker.Image{Labels: map[string]string{
				labelProject: "fixture", labelService: "string-build", LabelAppDockerfile: appDockerfile,
			}},
			want: Source{Kind: "compose", Path: appDockerfile},
		},
		{
			name: "dockerfile app built with docker build",
			img: docker.Image{Labels: map[string]string{
				labelApp: "id1", LabelAppDockerfile: appDockerfile, labelOCISource: "https://github.com/x/y",
			}},
			want: Source{Kind: "local", Path: appDockerfile},
		},
		{
			name: "dockerfile app built before the label",
			img:  docker.Image{Labels: map[string]string{labelProject: "shop", labelService: "app", labelApp: "id1"}},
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

func TestImageSourcesReadEachFileOnce(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	main, override := filepath.Join(dir, "compose.yaml"), filepath.Join(dir, "compose.override.yaml")
	projects := map[string]Project{
		"fixture": {Name: "fixture", WorkingDir: dir, ConfigFiles: []string{main, override}},
	}
	labels := func(service string) map[string]string {
		return map[string]string{labelProject: "fixture", labelService: service}
	}
	imgs := []docker.Image{
		{Labels: labels("string-build")},
		{Labels: labels("map-build")},
		{Labels: labels("inline")},
		{RepoDigests: []string{"redis@sha256:abc"}},
	}
	fs := newFiles()
	reads := map[string]int{}
	read := fs.read
	fs.read = func(name string) ([]byte, error) {
		reads[name]++
		return read(name)
	}
	got := imageSources(imgs, projects, fs)
	for i, img := range imgs {
		if want := ImageSource(img, projects); got[i] != want {
			t.Errorf("image %d: got %+v, want %+v", i, got[i], want)
		}
	}
	if reads[main] != 1 || reads[override] != 1 || len(reads) != 2 {
		t.Errorf("reads = %v, want each compose file once", reads)
	}
}
