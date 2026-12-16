package docker

import (
	"context"
	"errors"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/storage"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/client"
)

func TestRootFS(t *testing.T) {
	const id = "c0ffee"
	overlay2 := &storage.DriverData{Name: "overlay2", Data: map[string]string{"MergedDir": "/var/lib/docker/overlay2/x/merged"}}
	snapshot := &storage.Storage{RootFS: &storage.RootFSStorage{Snapshot: &storage.RootFSStorageSnapshot{Name: "overlayfs"}}}
	running := &container.State{Status: container.StateRunning, Running: true}
	exited := &container.State{Status: container.StateExited}
	linux := engineHost{rootDir: "/var/lib/docker"}
	tests := []struct {
		name     string
		c        container.InspectResponse
		h        engineHost
		wantDir  string
		wantNote string
	}{
		{
			name:    "graph driver reports MergedDir",
			c:       container.InspectResponse{ID: id, State: exited, GraphDriver: overlay2},
			h:       linux,
			wantDir: "/var/lib/docker/overlay2/x/merged",
		},
		{
			name:     "graph driver path inside Docker Desktop",
			c:        container.InspectResponse{ID: id, State: running, GraphDriver: overlay2},
			h:        engineHost{desktop: true, rootDir: "/var/lib/docker"},
			wantDir:  "/var/lib/docker/overlay2/x/merged",
			wantNote: noteDesktopVM,
		},
		{
			name:    "snapshotter, running: the daemon's mount point",
			c:       container.InspectResponse{ID: id, State: running, Storage: snapshot},
			h:       linux,
			wantDir: "/var/lib/docker/rootfs/overlayfs/c0ffee",
		},
		{
			name:    "snapshotter, rootless data root",
			c:       container.InspectResponse{ID: id, State: running, Storage: snapshot},
			h:       engineHost{rootDir: "/home/u/.local/share/docker"},
			wantDir: "/home/u/.local/share/docker/rootfs/overlayfs/c0ffee",
		},
		{
			name:     "snapshotter, stopped",
			c:        container.InspectResponse{ID: id, State: exited, Storage: snapshot},
			h:        linux,
			wantNote: noteSnapshotterStopped,
		},
		{
			name:     "snapshotter, running, data root unknown",
			c:        container.InspectResponse{ID: id, State: running, Storage: snapshot},
			wantNote: noteSnapshotterNoPath,
		},
		{
			name:     "snapshotter inside Docker Desktop",
			c:        container.InspectResponse{ID: id, State: exited, Storage: snapshot},
			h:        engineHost{desktop: true, rootDir: "/var/lib/docker"},
			wantNote: noteDesktopVM,
		},
		{
			name:     "driver without MergedDir (API before 1.52 with a snapshotter, vfs)",
			c:        container.InspectResponse{ID: id, State: running, GraphDriver: &storage.DriverData{Name: "overlayfs"}},
			h:        linux,
			wantNote: "The overlayfs storage driver does not expose the root filesystem path.",
		},
		{
			name:     "nothing reported",
			c:        container.InspectResponse{ID: id},
			h:        linux,
			wantNote: noteNoPath,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, note := rootFS(tt.c, tt.h)
			if dir != tt.wantDir || note != tt.wantNote {
				t.Errorf("got (%q, %q), want (%q, %q)", dir, note, tt.wantDir, tt.wantNote)
			}
		})
	}
}

func TestServiceContainerRootFS(t *testing.T) {
	inspect := client.ContainerInspectResult{Container: container.InspectResponse{
		ID:      "c1",
		Name:    "/app",
		State:   &container.State{Status: container.StateRunning, Running: true},
		Storage: &storage.Storage{RootFS: &storage.RootFSStorage{Snapshot: &storage.RootFSStorageSnapshot{Name: "overlayfs"}}},
	}}

	t.Run("reads Info once and caches it", func(t *testing.T) {
		api := &listAPI{inspect: inspect, info: client.SystemInfoResult{Info: system.Info{OperatingSystem: "Ubuntu 22.04.5 LTS", DockerRootDir: "/var/lib/docker"}}}
		s := NewService(api)
		for range 2 {
			got, err := s.Container(context.Background(), "c1")
			if err != nil {
				t.Fatal(err)
			}
			if got.RootFS != "/var/lib/docker/rootfs/overlayfs/c1" || got.RootFSNote != "" {
				t.Errorf("got (%q, %q)", got.RootFS, got.RootFSNote)
			}
		}
		if api.infoCalls != 1 {
			t.Errorf("Info called %d times, want 1", api.infoCalls)
		}
	})

	t.Run("Engine fills the cache", func(t *testing.T) {
		api := &listAPI{inspect: inspect, info: client.SystemInfoResult{Info: system.Info{OperatingSystem: "Docker Desktop", DockerRootDir: "/var/lib/docker"}}}
		s := NewService(api)
		if _, err := s.Engine(context.Background()); err != nil {
			t.Fatal(err)
		}
		got, err := s.Container(context.Background(), "c1")
		if err != nil {
			t.Fatal(err)
		}
		if got.RootFSNote != noteDesktopVM {
			t.Errorf("note = %q, want %q", got.RootFSNote, noteDesktopVM)
		}
		if api.infoCalls != 1 {
			t.Errorf("Info called %d times, want 1 (by Engine)", api.infoCalls)
		}
	})

	t.Run("failed Info is not fatal and not cached", func(t *testing.T) {
		api := &listAPI{inspect: inspect, infoErr: errors.New("info down")}
		s := NewService(api)
		got, err := s.Container(context.Background(), "c1")
		if err != nil {
			t.Fatal(err)
		}
		if got.RootFS != "" || got.RootFSNote != noteSnapshotterNoPath {
			t.Errorf("got (%q, %q)", got.RootFS, got.RootFSNote)
		}
		api.infoErr = nil
		api.info = client.SystemInfoResult{Info: system.Info{DockerRootDir: "/var/lib/docker"}}
		if got, _ := s.Container(context.Background(), "c1"); got.RootFS != "/var/lib/docker/rootfs/overlayfs/c1" {
			t.Errorf("after Info recovers: RootFS = %q", got.RootFS)
		}
	})
}
