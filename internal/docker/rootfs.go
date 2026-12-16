package docker

import (
	"context"
	"path"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// Root filesystem notes; the details screen shows them in place of the
// "needs root rights" hint.
const (
	noteDesktopVM          = "The root filesystem is inside the Docker Desktop VM."
	noteSnapshotterStopped = "The containerd image store mounts the root filesystem only while the container runs."
	noteSnapshotterNoPath  = "The containerd image store does not expose the root filesystem path."
	noteNoPath             = "The Engine does not report the root filesystem path."
)

// engineHost is what the root filesystem path depends on beyond the inspect:
// whether the Engine runs in Docker Desktop's VM, and its data root.
type engineHost struct {
	desktop bool
	rootDir string
}

// engineHost returns the cached Engine facts, reading them from Info the
// first time. A failed Info is not cached and leaves the facts unknown.
func (s *Service) engineHost(ctx context.Context) engineHost {
	s.mu.Lock()
	h, ok := s.host, s.hostKnown
	s.mu.Unlock()
	if ok {
		return h
	}
	res, err := s.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return engineHost{}
	}
	return s.rememberHost(res.Info.OperatingSystem, res.Info.DockerRootDir)
}

func (s *Service) rememberHost(operatingSystem, rootDir string) engineHost {
	h := engineHost{desktop: operatingSystem == "Docker Desktop", rootDir: rootDir}
	s.mu.Lock()
	s.host, s.hostKnown = h, true
	s.mu.Unlock()
	return h
}

// rootFS returns the host path of a container's root filesystem, and a note
// when there is no path or it cannot be reached from this machine.
func rootFS(c container.InspectResponse, h engineHost) (dir, note string) {
	if gd := c.GraphDriver; gd != nil {
		dir = gd.Data["MergedDir"]
	}
	// API 1.52 and later leave out GraphDriver for the containerd image store
	// and name the snapshotter in Storage instead; older API versions send
	// a GraphDriver with the snapshotter's name and no Data.
	var snapshotter string
	if st := c.Storage; st != nil && st.RootFS != nil && st.RootFS.Snapshot != nil {
		snapshotter = st.RootFS.Snapshot.Name
	}
	running := c.State != nil && c.State.Running
	// The daemon mounts a snapshot at <data root>/rootfs/<snapshotter>/<id>
	// on start and unmounts it on stop (daemon/snapshotter/mount.go, the
	// same in Engine 28 and 29). The path is on the Engine's machine, which
	// is Linux, hence path and not filepath.
	// TODO(linux): check the path on docker-ce with the containerd image
	// store; rootless Docker mounts it inside RootlessKit's namespace, so
	// there the host sees an empty folder.
	if dir == "" && snapshotter != "" && running && h.rootDir != "" && c.ID != "" {
		dir = path.Join(h.rootDir, "rootfs", snapshotter, c.ID)
	}
	switch {
	case h.desktop:
		return dir, noteDesktopVM
	case dir != "":
		return dir, ""
	case snapshotter != "" && !running:
		return "", noteSnapshotterStopped
	case snapshotter != "":
		return "", noteSnapshotterNoPath
	case c.GraphDriver != nil && c.GraphDriver.Name != "":
		return "", "The " + c.GraphDriver.Name + " storage driver does not expose the root filesystem path."
	default:
		return "", noteNoPath
	}
}
