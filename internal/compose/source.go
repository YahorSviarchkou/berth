package compose

import (
	"strings"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// Kinds of Source.
const (
	kindRegistry = "registry"
	kindCompose  = "compose"
	kindLabel    = "label"
	kindLocal    = "local"
)

// Source tells where an image comes from.
type Source struct {
	// Kind is "registry", "compose", "label" or "local".
	Kind string `json:"kind"`
	// Registry is the full repository name for Kind "registry", with the
	// registry host: docker.io/library/postgres, ghcr.io/owner/app.
	Registry string `json:"registry"`
	// Host is the registry host of Registry, its first path segment:
	// docker.io, ghcr.io, localhost:5000.
	Host string `json:"host"`
	// Path is the Dockerfile path for Kind "compose" (empty when neither the
	// compose files nor LabelAppDockerfile tell it) and for Kind "local"
	// (empty unless the image carries LabelAppDockerfile), or the
	// org.opencontainers.image.source value for Kind "label".
	Path string `json:"path"`
}

// ImageSource detects where img comes from; projects maps compose project
// names to projects, so images built by compose can point at their
// Dockerfile.
//
// A repo digest means the image came from (or went to) a registry. Without
// one, compose labels point at the Dockerfile of the service, then the OCI
// source label is used, and anything else counts as built locally. The
// image of a Dockerfile app names its Dockerfile in LabelAppDockerfile,
// which wins over the compose files (its spec came on stdin, so there are
// none) and the OCI label.
func ImageSource(img docker.Image, projects map[string]Project) Source {
	return imageSource(img, projects, newFiles())
}

// ImageSources is ImageSource for every image of imgs, in order. It reads
// each compose file at most once.
func ImageSources(imgs []docker.Image, projects map[string]Project) []Source {
	return imageSources(imgs, projects, newFiles())
}

func imageSources(imgs []docker.Image, projects map[string]Project, fs *files) []Source {
	out := make([]Source, len(imgs))
	for i, img := range imgs {
		out[i] = imageSource(img, projects, fs)
	}
	return out
}

func imageSource(img docker.Image, projects map[string]Project, fs *files) Source {
	if len(img.RepoDigests) > 0 {
		repo, _, _ := strings.Cut(img.RepoDigests[0], "@")
		full := normalizeRepository(repo)
		host, _, _ := strings.Cut(full, "/")
		return Source{Kind: kindRegistry, Registry: full, Host: host}
	}
	app := img.Labels[LabelAppDockerfile]
	project, service := img.Labels[labelProject], img.Labels[labelService]
	if project != "" && service != "" {
		if app != "" {
			return Source{Kind: kindCompose, Path: app}
		}
		// An unknown path stays empty; the UI shows the source without it.
		path, _ := dockerfilePath(projects[project], service, fs)
		return Source{Kind: kindCompose, Path: path}
	}
	if app != "" {
		// Built with the docker build command Berth shows for an app.
		return Source{Kind: kindLocal, Path: app}
	}
	if src := img.Labels[labelOCISource]; src != "" {
		return Source{Kind: kindLabel, Path: src}
	}
	return Source{Kind: kindLocal}
}

// normalizeRepository expands a familiar repository name the way Docker
// does: postgres → docker.io/library/postgres, dpage/pgadmin4 →
// docker.io/dpage/pgadmin4. A first part with a dot or a port, or
// "localhost", is a registry host and stays.
func normalizeRepository(repo string) string {
	host, rest, ok := strings.Cut(repo, "/")
	if !ok || (!strings.ContainsAny(host, ".:") && host != "localhost") {
		host, rest = "docker.io", repo
	}
	if host == "index.docker.io" {
		host = "docker.io"
	}
	if host == "docker.io" && !strings.Contains(rest, "/") {
		rest = "library/" + rest
	}
	return host + "/" + rest
}
