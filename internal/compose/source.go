package compose

import (
	"cmp"
	"slices"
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
	// Path is the Dockerfile path for Kind "compose" (empty when the compose
	// files do not tell it) and for Kind "local" (empty unless the image
	// carries LabelAppDockerfile), or the
	// org.opencontainers.image.source value for Kind "label".
	Path string `json:"path"`
}

// ImageSource detects where img comes from; cs are the containers on
// Docker, whose labels tell the compose files of a project.
//
// A repo digest means the image came from (or went to) a registry. Without
// one, compose labels point at the Dockerfile of the service. Some compose
// versions do not label the images they build: then the compose containers
// that run the image name the service, and the image counts as built by
// compose only when the compose files give that service's Dockerfile, since
// a service can also run an image someone built with docker build. After
// that the OCI source label is used, and anything else counts as built
// locally. The OCI label comes after the containers because an image
// inherits it from its base image, where it names the base's repository.
//
// The image of a Dockerfile app names its Dockerfile in LabelAppDockerfile
// and always counts as built locally: its spec came on stdin, so there are
// no compose files to read, and whether the image carries compose's own
// labels depends on the compose version.
func ImageSource(img docker.Image, cs []docker.Container) Source {
	return ImageSources([]docker.Image{img}, cs)[0]
}

// ImageSources is ImageSource for every image of imgs, in order. It reads
// each compose file at most once.
func ImageSources(imgs []docker.Image, cs []docker.Container) []Source {
	return imageSources(imgs, cs, newFiles())
}

func imageSources(imgs []docker.Image, cs []docker.Container, fs *files) []Source {
	projects, runs := projectsAndRuns(cs)
	out := make([]Source, len(imgs))
	for i, img := range imgs {
		out[i] = imageSource(img, projects, runs[imageKey(img.ID)], fs)
	}
	return out
}

// serviceRun is a compose container seen from the image it runs.
type serviceRun struct {
	project Project
	service string
}

// projectsAndRuns reads the labels of the compose containers in cs: the
// projects by name, and what runs each image, by imageKey. Neither depends
// on the order of cs when several containers disagree.
func projectsAndRuns(cs []docker.Container) (map[string]Project, map[string][]serviceRun) {
	cs = slices.Clone(cs)
	slices.SortFunc(cs, func(a, b docker.Container) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	projects := make(map[string]Project)
	runs := make(map[string][]serviceRun)
	for _, c := range cs {
		p, ok := ProjectFromLabels(c.Labels)
		if !ok {
			continue
		}
		if known, ok := projects[p.Name]; !ok || len(known.ConfigFiles) == 0 {
			projects[p.Name] = p
		}
		// A hook can run another image than its service's.
		if service := c.Labels[labelService]; service != "" && c.ImageID != "" && !docker.IsHook(c.Labels) {
			key := imageKey(c.ImageID)
			runs[key] = append(runs[key], serviceRun{project: p, service: service})
		}
	}
	return projects, runs
}

// imageKey is an image ID without its algorithm, which not every source of
// IDs carries.
func imageKey(id string) string {
	return strings.TrimPrefix(id, "sha256:")
}

func imageSource(img docker.Image, projects map[string]Project, runs []serviceRun, fs *files) Source {
	// TODO(discuss): with the containerd image store, the default of new
	// Docker 29 installs, moby gives every tagged image a repo digest, so an
	// image built locally reads as "registry" here and never gets further.
	// What should tell a local build from a pull there?
	if len(img.RepoDigests) > 0 {
		repo, _, _ := strings.Cut(img.RepoDigests[0], "@")
		full := normalizeRepository(repo)
		host, _, _ := strings.Cut(full, "/")
		return Source{Kind: kindRegistry, Registry: full, Host: host}
	}
	if app := img.Labels[LabelAppDockerfile]; app != "" {
		return Source{Kind: kindLocal, Path: app}
	}
	project, service := img.Labels[labelProject], img.Labels[labelService]
	if project != "" && service != "" {
		// An unknown path stays empty; the UI shows the source without it.
		path, _ := dockerfilePath(projects[project], service, fs)
		return Source{Kind: kindCompose, Path: path}
	}
	for _, r := range runs {
		if path, err := dockerfilePath(r.project, r.service, fs); err == nil {
			return Source{Kind: kindCompose, Path: path}
		}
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
