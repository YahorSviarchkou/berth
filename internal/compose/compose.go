// Package compose reads compose projects from container labels, groups
// containers by project and finds where images come from.
package compose

import (
	"errors"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

var errNotImplemented = errors.New("not implemented")

// ErrUnknown means the Dockerfile of a service cannot be found from its
// compose files.
var ErrUnknown = errors.New("dockerfile path unknown")

// Project is a compose project as described by the labels of its containers.
type Project struct {
	Name       string `json:"name"`
	WorkingDir string `json:"workingDir"`
	// ConfigFiles are the compose files as absolute host paths.
	ConfigFiles []string `json:"configFiles"`
}

// ProjectFromLabels reads the com.docker.compose.project* labels. It reports
// false for containers that do not belong to a compose project.
func ProjectFromLabels(labels map[string]string) (Project, bool) {
	return Project{}, false
}

// Group is one block of the containers list: the containers of one compose
// project, or the standalone containers.
type Group struct {
	Project Project `json:"project"`
	// Standalone marks the group of containers without a compose project;
	// its Project is empty.
	Standalone bool               `json:"standalone"`
	Containers []docker.Container `json:"containers"`
}

// GroupContainers groups containers by compose project.
func GroupContainers(cs []docker.Container) []Group {
	return nil
}

// DockerfilePath returns the host path of the Dockerfile that builds service
// in p, from build.context and build.dockerfile in the compose files. It
// returns ErrUnknown when the compose files do not say.
func DockerfilePath(p Project, service string) (string, error) {
	return "", errNotImplemented
}

// Source tells where an image comes from.
type Source struct {
	// Kind is "registry", "compose", "label" or "local".
	Kind string `json:"kind"`
	// Registry is the registry host for Kind "registry".
	Registry string `json:"registry"`
	// Path is the Dockerfile path for Kind "compose", or the
	// org.opencontainers.image.source value for Kind "label".
	Path string `json:"path"`
}

// ImageSource detects where img comes from; projects maps compose project
// names to projects, so images built by compose can point at their
// Dockerfile.
func ImageSource(img docker.Image, projects map[string]Project) Source {
	return Source{}
}
