package docker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/client"
)

// ProjectLabel holds the compose project of a container, network, volume or
// image. A network or volume that carries it belongs to the project; for a
// container ask ContainerProject.
const ProjectLabel = "com.docker.compose.project"

// OneoffLabel is set by compose on the containers of services ("False") and
// of docker compose run ("True"), never on an image, a network or a volume.
const OneoffLabel = "com.docker.compose.oneoff"

// HookLabel is set by compose on the containers of pre_start hooks, which
// carry their service's name and no OneoffLabel. They stay only when the
// hook failed.
const HookLabel = "com.docker.compose.hook"

// ContainerProject returns the compose project a container with these
// labels belongs to, orphans of services removed from the compose file
// included, or "" for a standalone container.
//
// The project label alone does not tell: a container started with docker
// run from an image compose built inherits the image's project and service
// labels. OneoffLabel, whatever its value, or HookLabel says compose made
// the container.
func ContainerProject(labels map[string]string) string {
	_, oneoff := labels[OneoffLabel]
	if !oneoff && !IsHook(labels) {
		return ""
	}
	return labels[ProjectLabel]
}

// IsHook reports whether a container with these labels ran a hook of its
// service, maybe on another image than the service's.
func IsHook(labels map[string]string) bool {
	_, ok := labels[HookLabel]
	return ok
}

// IsReplica reports whether a container with these labels is one of its
// compose service's own, so that its state is the service's: not one of
// docker compose run and not a hook.
func IsReplica(labels map[string]string) bool {
	return ContainerProject(labels) != "" && labels[OneoffLabel] != "True" && !IsHook(labels)
}

// ProjectContainer is a container of a compose project.
type ProjectContainer struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
	// Volumes are the names of the volumes it mounts.
	Volumes []string `json:"volumes"`
}

// ProjectNetwork is a network created for a compose project.
type ProjectNetwork struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ProjectVolume is a volume that removing a compose project can delete: a
// named volume of the project, or an anonymous one its containers mount.
// UsedByOthers holds the containers outside the project that mount it.
type ProjectVolume struct {
	Name         string   `json:"name"`
	Anonymous    bool     `json:"anonymous"`
	UsedByOthers []string `json:"usedByOthers"`
}

// ProjectResources is what removing a compose project deletes, the volumes
// only when the user asks for them.
type ProjectResources struct {
	Project    string             `json:"project"`
	Containers []ProjectContainer `json:"containers"`
	Networks   []ProjectNetwork   `json:"networks"`
	Volumes    []ProjectVolume    `json:"volumes"`
}

// ProjectResources finds the containers, networks and candidate volumes of
// the compose project by its labels, so a project whose compose files are
// gone is found as well.
func (s *Service) ProjectResources(ctx context.Context, project string) (ProjectResources, error) {
	if project == "" {
		return ProjectResources{}, errors.New("no project selected")
	}
	cs, err := s.listContainers(ctx)
	if err != nil {
		return ProjectResources{}, err
	}
	byLabel := make(client.Filters).Add("label", ProjectLabel+"="+project)
	nets, err := s.api.NetworkList(ctx, client.NetworkListOptions{Filters: byLabel})
	if err != nil {
		return ProjectResources{}, fmt.Errorf("list networks: %w", err)
	}
	vols, err := s.api.VolumeList(ctx, client.VolumeListOptions{Filters: byLabel})
	if err != nil {
		return ProjectResources{}, fmt.Errorf("list volumes: %w", err)
	}

	res := ProjectResources{
		Project:    project,
		Containers: []ProjectContainer{},
		Networks:   []ProjectNetwork{},
		Volumes:    []ProjectVolume{},
	}
	candidates := make(map[string]bool)
	others := make(map[string][]string)
	for _, c := range cs {
		name := containerName(c.Names)
		mine := ContainerProject(c.Labels) == project
		var mounted []string
		for _, m := range c.Mounts {
			if m.Type != mount.TypeVolume || m.Name == "" {
				continue
			}
			mounted = append(mounted, m.Name)
			switch {
			case !mine:
				others[m.Name] = append(others[m.Name], name)
			case IsAnonymousVolume(m.Name):
				candidates[m.Name] = true
			}
		}
		if mine {
			res.Containers = append(res.Containers, ProjectContainer{ID: c.ID, Name: name, State: string(c.State), Volumes: orEmpty(mounted)})
		}
	}
	// The filters already match the label; checking it again keeps an
	// Engine that ignores a filter from widening what gets deleted.
	for _, n := range nets.Items {
		if n.Labels[ProjectLabel] != project || isBuiltinNetwork(n.Name) {
			continue
		}
		res.Networks = append(res.Networks, ProjectNetwork{ID: n.ID, Name: n.Name})
	}
	for _, v := range vols.Items {
		if v.Labels[ProjectLabel] == project {
			candidates[v.Name] = true
		}
	}
	for name := range candidates {
		users := slices.Clone(others[name])
		slices.Sort(users)
		res.Volumes = append(res.Volumes, ProjectVolume{
			Name:         name,
			Anonymous:    IsAnonymousVolume(name),
			UsedByOthers: orEmpty(slices.Compact(users)),
		})
	}

	slices.SortFunc(res.Containers, func(a, b ProjectContainer) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(res.Networks, func(a, b ProjectNetwork) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	slices.SortFunc(res.Volumes, func(a, b ProjectVolume) int {
		return cmp.Or(compareBool(a.Anonymous, b.Anonymous), cmp.Compare(a.Name, b.Name))
	})
	return res, nil
}

func isBuiltinNetwork(name string) bool {
	return name == "bridge" || name == "host" || name == "none"
}

// RemoveProject deletes exactly the given containers, networks and volumes,
// as docker compose down does: it stops the running containers, removes the
// containers without their volumes, then the networks, then the volumes.
// It goes on past a failure and returns one error naming what is left.
// Objects already gone count as removed.
func (s *Service) RemoveProject(ctx context.Context, containerIDs, networkIDs, volumeNames []string) error {
	cs, err := s.listContainers(ctx)
	if err != nil {
		return err
	}
	type known struct{ name, state string }
	byID := make(map[string]known, len(cs))
	for _, c := range cs {
		byID[c.ID] = known{containerName(c.Names), string(c.State)}
	}
	netNames := make(map[string]string)
	if len(networkIDs) > 0 {
		nets, err := s.api.NetworkList(ctx, client.NetworkListOptions{})
		if err != nil {
			return fmt.Errorf("list networks: %w", err)
		}
		for _, n := range nets.Items {
			netNames[n.ID] = n.Name
		}
	}

	var failed []string
	fail := func(what, name string, err error) {
		failed = append(failed, fmt.Sprintf("%s %s (%v)", what, name, err))
	}
	for _, id := range containerIDs {
		c, ok := byID[id]
		if !ok {
			continue // removed meanwhile
		}
		if !isStoppedState(c.state) {
			if _, err := s.api.ContainerStop(ctx, id, client.ContainerStopOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
				fail("container", c.name, fmt.Errorf("stop: %w", err))
				continue
			}
		}
		// Anonymous volumes stay unless they are in volumeNames: the
		// volumes step removes those by name.
		if _, err := s.api.ContainerRemove(ctx, id, client.ContainerRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
			fail("container", c.name, err)
		}
	}
	for _, id := range networkIDs {
		if _, err := s.api.NetworkRemove(ctx, id, client.NetworkRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
			fail("network", cmp.Or(netNames[id], shortID(id)), err)
		}
	}
	for _, name := range volumeNames {
		if _, err := s.api.VolumeRemove(ctx, name, client.VolumeRemoveOptions{}); err != nil && !cerrdefs.IsNotFound(err) {
			fail("volume", name, err)
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("could not remove %s", strings.Join(failed, "; "))
	}
	return nil
}

// isStoppedState matches the frontend's isStopped: such a container can be
// removed without stopping it.
func isStoppedState(state string) bool {
	return state == "exited" || state == "created" || state == "dead"
}
