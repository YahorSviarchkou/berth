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
	cs := []docker.Container{
		// Sorts first and has no path labels: it must not hide the files.
		byHand("a-by-hand", "fixture", "string-build"),
		fixtureCtr(dir, "fixture-image-only-1", "image-only", ""),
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
			want: Source{Kind: "local", Path: appDockerfile},
		},
		{
			name: "dockerfile app label wins over the compose files",
			img: docker.Image{Labels: map[string]string{
				labelProject: "fixture", labelService: "string-build", LabelAppDockerfile: appDockerfile,
			}},
			want: Source{Kind: "local", Path: appDockerfile},
		},
		{
			name: "dockerfile app without the compose labels",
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
			if got := ImageSource(tt.img, cs); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// fixtureCtr is a container compose created for service of the fixture
// project in dir, running image.
func fixtureCtr(dir, name, service, image string, extra ...string) docker.Container {
	c := ctr(name, "fixture", service, append([]string{
		labelWorkingDir, dir, labelConfigFiles, filepath.Join(dir, "compose.yaml"),
	}, extra...)...)
	c.ImageID = image
	return c
}

// Images without compose labels: the containers that run them tell whether
// compose built them.
func TestImageSourceFromContainers(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	const id = "sha256:img"
	img := docker.Image{ID: id}
	labelled := docker.Image{ID: id, Labels: map[string]string{labelOCISource: "https://github.com/x/base"}}
	built := Source{Kind: "compose", Path: filepath.Join(dir, "app", "Dockerfile")}
	local := Source{Kind: "local"}
	inherited := byHand("by-hand", "fixture", "string-build")
	inherited.ImageID = id
	inherited.Labels[labelWorkingDir] = dir
	inherited.Labels[labelConfigFiles] = filepath.Join(dir, "compose.yaml")
	stdin := ctr("web-app-1", "web", "app", labelWorkingDir, dir, labelConfigFiles, "-")
	stdin.ImageID = id
	noPrefix := fixtureCtr(dir, "f-1", "string-build", "img")

	tests := []struct {
		name string
		img  docker.Image
		cs   []docker.Container
		want Source
	}{
		{"service with a build section", img, []docker.Container{fixtureCtr(dir, "f-1", "string-build", id)}, built},
		{"compose run container", img, []docker.Container{fixtureCtr(dir, "f-1", "string-build", id, docker.OneoffLabel, "True")}, built},
		{"image ID without its algorithm", img, []docker.Container{noPrefix}, built},
		{"service with image only", img, []docker.Container{fixtureCtr(dir, "f-1", "image-only", id)}, local},
		{"service not in the files", img, []docker.Container{fixtureCtr(dir, "f-1", "gone", id)}, local},
		{"build section without a known path", img, []docker.Container{fixtureCtr(dir, "f-1", "inline", id)}, local},
		{"container of another image", img, []docker.Container{fixtureCtr(dir, "f-1", "string-build", "sha256:other")}, local},
		{"container not made by compose", img, []docker.Container{inherited}, local},
		{"hook of a service with a build section", img, []docker.Container{fixtureCtr(dir, "f-1", "string-build", id, docker.HookLabel, "pre_start")}, local},
		{"project on stdin", img, []docker.Container{stdin}, local},
		{
			"image-only service beside the one that builds it", img,
			[]docker.Container{fixtureCtr(dir, "a-1", "image-only", id), fixtureCtr(dir, "b-1", "string-build", id)},
			built,
		},
		{"wins over an inherited oci label", labelled, []docker.Container{fixtureCtr(dir, "f-1", "string-build", id)}, built},
		{"oci label of an image compose did not build", labelled, []docker.Container{fixtureCtr(dir, "f-1", "image-only", id)}, Source{Kind: "label", Path: "https://github.com/x/base"}},
		{
			"digest wins", docker.Image{ID: id, RepoDigests: []string{"redis@sha256:abc"}},
			[]docker.Container{fixtureCtr(dir, "f-1", "string-build", id)},
			Source{Kind: "registry", Registry: "docker.io/library/redis", Host: "docker.io"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ImageSource(tt.img, tt.cs); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// With the containerd image store every tagged image has a repo digest: the
// origin the Engine recorded tells a local build from a pull. The cases are
// what Docker 29.10 answers.
func TestImageSourceFromOrigin(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	digest := func(repos ...string) []string {
		out := []string{}
		for _, r := range repos {
			out = append(out, r+"@sha256:abc")
		}
		return out
	}
	built := docker.Origin{Known: true, Built: true}
	pulled := func(repos ...string) docker.Origin { return docker.Origin{Known: true, Pulled: repos} }
	registry := func(host, repo string) Source {
		return Source{Kind: "registry", Registry: host + "/" + repo, Host: host}
	}
	dockerfile := filepath.Join(dir, "app", "Dockerfile")
	labels := map[string]string{labelProject: "fixture", labelService: "string-build"}
	cs := []docker.Container{fixtureCtr(dir, "f-1", "string-build", "sha256:run")}

	tests := []struct {
		name string
		img  docker.Image
		want Source
	}{
		{"pulled", docker.Image{RepoDigests: digest("redis"), Origin: pulled("docker.io/library/redis")}, registry("docker.io", "library/redis")},
		{"docker build", docker.Image{RepoDigests: digest("berth-dev-plain"), Origin: built}, Source{Kind: "local"}},
		{"docker build on a registry's name", docker.Image{RepoDigests: digest("ghcr.io/berth-dev/x"), Origin: built}, Source{Kind: "local"}},
		{"compose build", docker.Image{RepoDigests: digest("fixture-string-build"), Labels: labels, Origin: built}, Source{Kind: "compose", Path: dockerfile}},
		{"compose build without labels", docker.Image{ID: "sha256:run", RepoDigests: digest("fixture-string-build"), Origin: built}, Source{Kind: "compose", Path: dockerfile}},
		{
			"dockerfile app",
			docker.Image{RepoDigests: digest("web-app"), Labels: map[string]string{labelApp: "id1", LabelAppDockerfile: "/srv/web/Dockerfile"}, Origin: built},
			Source{Kind: "local", Path: "/srv/web/Dockerfile"},
		},
		{"pulled, then only its new tag kept", docker.Image{RepoDigests: digest("berth-dev-only"), Origin: pulled("docker.io/library/alpine")}, registry("docker.io", "library/alpine")},
		{"pulled and tagged", docker.Image{RepoDigests: digest("berth-dev-retag", "busybox"), Origin: pulled("docker.io/library/busybox")}, registry("docker.io", "library/busybox")},
		{"pulled from a registry with a port", docker.Image{RepoDigests: digest("mine", "localhost:5000/app"), Origin: pulled("localhost/app")}, registry("localhost:5000", "app")},
		{"pulled with compose labels", docker.Image{RepoDigests: digest("ghcr.io/x/y"), Labels: labels, Origin: pulled("ghcr.io/x/y")}, registry("ghcr.io", "x/y")},
		{"built, then pushed", docker.Image{RepoDigests: digest("localhost:5000/app"), Origin: docker.Origin{Known: true, Built: true, Pulled: []string{"localhost/app"}}}, Source{Kind: "local"}},
		{"docker commit or the classic builder", docker.Image{RepoDigests: digest("berth-dev-commit"), Origin: docker.Origin{Known: true}}, Source{Kind: "local"}},
		{"origin not recorded", docker.Image{RepoDigests: digest("berth-dev-plain")}, registry("docker.io", "library/berth-dev-plain")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ImageSource(tt.img, cs); got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Two services build the image: the answer does not depend on the order
// the Engine lists the containers in.
func TestImageSourceIsDeterministic(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	a := fixtureCtr(dir, "a-1", "string-build", "sha256:img")
	b := fixtureCtr(dir, "b-1", "map-build", "sha256:img")
	want := Source{Kind: "compose", Path: filepath.Join(dir, "app", "Dockerfile")}
	for _, cs := range [][]docker.Container{{a, b}, {b, a}} {
		if got := ImageSource(docker.Image{ID: "sha256:img"}, cs); got != want {
			t.Errorf("containers %s, %s: got %+v, want %+v", cs[0].Name, cs[1].Name, got, want)
		}
	}
}

func TestImageSourcesReadEachFileOnce(t *testing.T) {
	dir, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	main, override := filepath.Join(dir, "compose.yaml"), filepath.Join(dir, "compose.override.yaml")
	files := []string{labelWorkingDir, dir, labelConfigFiles, main + "," + override}
	unlabelled := ctr("fixture-map-build-1", "fixture", "map-build", files...)
	unlabelled.ImageID = "sha256:unlabelled"
	cs := []docker.Container{ctr("fixture-string-build-1", "fixture", "string-build", files...), unlabelled}
	labels := func(service string) map[string]string {
		return map[string]string{labelProject: "fixture", labelService: service}
	}
	imgs := []docker.Image{
		{Labels: labels("string-build")},
		{Labels: labels("map-build")},
		{Labels: labels("inline")},
		{ID: "sha256:unlabelled"},
		{RepoDigests: []string{"redis@sha256:abc"}},
	}
	fs := newFiles()
	reads := map[string]int{}
	read := fs.read
	fs.read = func(name string) ([]byte, error) {
		reads[name]++
		return read(name)
	}
	got := imageSources(imgs, cs, fs)
	for i, img := range imgs {
		if want := ImageSource(img, cs); got[i] != want {
			t.Errorf("image %d: got %+v, want %+v", i, got[i], want)
		}
	}
	if reads[main] != 1 || reads[override] != 1 || len(reads) != 2 {
		t.Errorf("reads = %v, want each compose file once", reads)
	}
}
