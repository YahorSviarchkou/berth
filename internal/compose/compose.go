// Package compose reads compose projects from container labels, groups
// containers by project and finds where images come from.
package compose

import (
	"cmp"
	"slices"
	"strings"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// Labels compose puts on the containers and images it creates.
const (
	labelProject     = "com.docker.compose.project"
	labelWorkingDir  = "com.docker.compose.project.working_dir"
	labelConfigFiles = "com.docker.compose.project.config_files"
	labelService     = "com.docker.compose.service"
	labelOCISource   = "org.opencontainers.image.source"
	// labelApp marks the containers of a Dockerfile app with its ID
	// (apps.Label; apps imports this package).
	labelApp = "berth.app"
)

// LabelProject holds the compose project of a container, network or volume.
const LabelProject = labelProject

// LabelAppDockerfile holds, on the image of a Dockerfile app, the absolute
// host path of its Dockerfile (apps.DockerfileLabel).
const LabelAppDockerfile = "berth.app.dockerfile"

// LabelOneoff is set by compose on every container it creates, never on
// an image. A container started from a compose-built image with docker run
// inherits the image's project and service labels, but not this one.
const LabelOneoff = "com.docker.compose.oneoff"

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
	name := labels[labelProject]
	if name == "" {
		return Project{}, false
	}
	files := []string{}
	for _, f := range strings.Split(labels[labelConfigFiles], ",") {
		// A project whose spec came on stdin has no file to read.
		if f = strings.TrimSpace(f); f != "" && !isStdin(f) {
			files = append(files, f)
		}
	}
	return Project{Name: name, WorkingDir: labels[labelWorkingDir], ConfigFiles: files}, true
}

// Group is one block of the containers list: the containers of one compose
// project, or the standalone containers.
type Group struct {
	Project Project `json:"project"`
	// Standalone marks the group of containers without a compose project;
	// its Project is empty.
	Standalone bool `json:"standalone"`
	// App is the ID of the Dockerfile app the project runs, from the
	// berth.app label; empty for a compose project.
	App        string             `json:"app"`
	Containers []docker.Container `json:"containers"`
}

// GroupContainers groups containers by compose project. Projects come in
// name order with their containers ordered by service, then name; containers
// outside any project form one standalone group at the end.
func GroupContainers(cs []docker.Container) []Group {
	byName := make(map[string]*Group)
	standalone := &Group{Standalone: true, Containers: []docker.Container{}}
	for _, c := range cs {
		p, ok := ProjectFromLabels(c.Labels)
		if !ok {
			standalone.Containers = append(standalone.Containers, c)
			continue
		}
		g := byName[p.Name]
		if g == nil {
			g = &Group{Project: p, Containers: []docker.Container{}}
			byName[p.Name] = g
		} else if g.Project.WorkingDir == "" && len(g.Project.ConfigFiles) == 0 {
			// A container added to the project by hand may lack the path
			// labels; take them from one that has them.
			g.Project = p
		}
		if g.App == "" {
			g.App = c.Labels[labelApp]
		}
		g.Containers = append(g.Containers, c)
	}
	out := make([]Group, 0, len(byName)+1)
	for _, g := range byName {
		slices.SortFunc(g.Containers, func(a, b docker.Container) int {
			return cmp.Or(cmp.Compare(a.Labels[labelService], b.Labels[labelService]), cmp.Compare(a.Name, b.Name))
		})
		out = append(out, *g)
	}
	slices.SortFunc(out, func(a, b Group) int { return cmp.Compare(a.Project.Name, b.Project.Name) })
	if len(standalone.Containers) > 0 {
		out = append(out, *standalone)
	}
	return out
}
