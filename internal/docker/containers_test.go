package docker

import (
	"context"
	"errors"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/storage"
	"github.com/moby/moby/client"
)

func TestServiceContainers(t *testing.T) {
	api := &listAPI{containers: client.ContainerListResult{Items: []container.Summary{
		{
			ID: "b1", Names: []string{"/web"}, Image: "nginx:1.27-alpine", ImageID: "sha256:n",
			State: container.StateRunning, Status: "Up 5 minutes", Created: 100,
			Ports: []container.PortSummary{
				{IP: netip.MustParseAddr("::"), PrivatePort: 80, PublicPort: 18080, Type: "tcp"},
				{IP: netip.MustParseAddr("0.0.0.0"), PrivatePort: 80, PublicPort: 18080, Type: "tcp"},
				{PrivatePort: 443, Type: "tcp"},
				{IP: netip.MustParseAddr("127.0.0.1"), PrivatePort: 22, PublicPort: 2222, Type: "tcp"},
			},
			Labels: map[string]string{"a": "b"},
		},
		{ID: "a1", Names: []string{"/app"}, State: container.StateExited, Status: "Exited (0)"},
	}}}
	got, err := NewService(api).Containers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Container{
		{ID: "a1", Name: "app", State: "exited", Status: "Exited (0)", Ports: []Port{}, Labels: map[string]string{}},
		{
			ID: "b1", Name: "web", Image: "nginx:1.27-alpine", ImageID: "sha256:n", State: "running",
			Status: "Up 5 minutes", Created: 100,
			Ports: []Port{
				{IP: "127.0.0.1", PrivatePort: 22, PublicPort: 2222, Type: "tcp"},
				{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 18080, Type: "tcp"},
				{PrivatePort: 443, Type: "tcp"},
			},
			Labels: map[string]string{"a": "b"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if opts := api.calls[0].(client.ContainerListOptions); !opts.All {
		t.Error("ContainerList without All: stopped containers are missing")
	}
}

func TestServiceContainersError(t *testing.T) {
	errDown := errors.New("daemon down")
	_, err := NewService(&listAPI{containersErr: errDown}).Containers(context.Background())
	if !errors.Is(err, errDown) {
		t.Fatalf("err = %v, want %v", err, errDown)
	}
}

func TestNormalizePorts(t *testing.T) {
	tests := []struct {
		name string
		in   []Port
		want []Port
	}{
		{
			name: "IPv6 twin of an any-address binding is dropped",
			in: []Port{
				{IP: "::", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
				{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			},
			want: []Port{{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
		},
		{
			name: "IPv6 twin of a loopback binding is dropped",
			in: []Port{
				{IP: "::1", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
				{IP: "127.0.0.1", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			},
			want: []Port{{IP: "127.0.0.1", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
		},
		{
			name: "only IPv6 stays",
			in:   []Port{{IP: "::", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
			want: []Port{{IP: "::", PrivatePort: 80, PublicPort: 8080, Type: "tcp"}},
		},
		{
			name: "different host addresses stay",
			in: []Port{
				{IP: "192.168.1.5", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
				{IP: "127.0.0.1", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			},
			want: []Port{
				{IP: "127.0.0.1", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
				{IP: "192.168.1.5", PrivatePort: 80, PublicPort: 8080, Type: "tcp"},
			},
		},
		{
			name: "tcp and udp of one port stay, sorted by private port",
			in: []Port{
				{PrivatePort: 6379, Type: "tcp"},
				{IP: "0.0.0.0", PrivatePort: 53, PublicPort: 53, Type: "udp"},
				{IP: "0.0.0.0", PrivatePort: 53, PublicPort: 53, Type: "tcp"},
			},
			want: []Port{
				{IP: "0.0.0.0", PrivatePort: 53, PublicPort: 53, Type: "tcp"},
				{IP: "0.0.0.0", PrivatePort: 53, PublicPort: 53, Type: "udp"},
				{PrivatePort: 6379, Type: "tcp"},
			},
		},
		{
			name: "empty",
			in:   []Port{},
			want: []Port{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizePorts(tt.in); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestContainerName(t *testing.T) {
	tests := []struct {
		names []string
		want  string
	}{
		{[]string{"/web"}, "web"},
		{[]string{"/app/db", "/db"}, "db"},
		{[]string{"/a/b"}, "a/b"},
		{nil, ""},
	}
	for _, tt := range tests {
		if got := containerName(tt.names); got != tt.want {
			t.Errorf("containerName(%q) = %q, want %q", tt.names, got, tt.want)
		}
	}
}

func TestServiceContainer(t *testing.T) {
	api := &listAPI{inspect: client.ContainerInspectResult{Container: container.InspectResponse{
		ID:           "c1",
		Name:         "/berth-dev-app-1",
		Created:      "2026-12-16T10:00:00.123456789Z",
		Path:         "sh",
		Args:         []string{"-c", "sleep 300"},
		Image:        "sha256:img",
		RestartCount: 2,
		State: &container.State{
			Status: container.StateExited, ExitCode: 137,
			StartedAt: "2026-12-16T10:00:01Z", FinishedAt: "2026-12-16T10:05:00Z",
		},
		Config: &container.Config{
			Image:      "berth-dev-app",
			WorkingDir: "/srv/app",
			Labels:     map[string]string{"berth.test": "true"},
			Env:        []string{"PATH=/usr/bin", "API_TOKEN=x=y", "EMPTY=", "BARE"},
		},
		HostConfig: &container.HostConfig{Tmpfs: map[string]string{"/tmp": "", "/run": "ro,size=1m"}},
		Mounts: []container.MountPoint{
			{Type: mount.TypeVolume, Name: "uploads", Source: "/var/lib/docker/volumes/uploads/_data", Destination: "/app/uploads", RW: true},
			{Type: mount.TypeBind, Name: "ignored", Source: "/host/config", Destination: "/app/config", RW: false},
		},
		NetworkSettings: &container.NetworkSettings{
			Networks: map[string]*network.EndpointSettings{"zeta": {}, "alpha": {}},
			Ports: network.PortMap{
				network.MustParsePort("80/tcp"): {
					{HostIP: netip.MustParseAddr("0.0.0.0"), HostPort: "18080"},
					{HostIP: netip.MustParseAddr("::"), HostPort: "18080"},
				},
				network.MustParsePort("443/tcp"): nil,
			},
		},
		GraphDriver: &storage.DriverData{Name: "overlay2", Data: map[string]string{"MergedDir": "/var/lib/docker/overlay2/x/merged"}},
	}}}
	got, err := NewService(api).Container(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	want := ContainerDetail{
		Container: Container{
			ID: "c1", Name: "berth-dev-app-1", Image: "berth-dev-app", ImageID: "sha256:img",
			State: "exited", Created: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC).Unix(),
			Ports: []Port{
				{IP: "0.0.0.0", PrivatePort: 80, PublicPort: 18080, Type: "tcp"},
				{PrivatePort: 443, Type: "tcp"},
			},
			Labels: map[string]string{"berth.test": "true"},
		},
		StartedAt: "2026-12-16T10:00:01Z", FinishedAt: "2026-12-16T10:05:00Z",
		ExitCode: 137, RestartCount: 2,
		Command: "sh -c sleep 300",
		Env: []EnvVar{
			{Name: "PATH", Value: "/usr/bin"},
			{Name: "API_TOKEN", Value: "x=y", Secret: true},
			{Name: "EMPTY"},
			{Name: "BARE"},
		},
		Mounts: []Mount{
			{Type: "bind", Source: "/host/config", Destination: "/app/config", ReadOnly: true},
			{Type: "volume", Name: "uploads", Source: "/var/lib/docker/volumes/uploads/_data", Destination: "/app/uploads"},
		},
		Tmpfs:      []TmpfsMount{{Target: "/run", Options: "ro,size=1m"}, {Target: "/tmp"}},
		Networks:   []string{"alpha", "zeta"},
		RootFS:     "/var/lib/docker/overlay2/x/merged",
		WorkingDir: "/srv/app",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestServiceContainerSparseInspect(t *testing.T) {
	// The containerd image store may leave out GraphDriver; nothing else is
	// guaranteed either.
	api := &listAPI{inspect: client.ContainerInspectResult{Container: container.InspectResponse{ID: "c1", Name: "/x"}}}
	got, err := NewService(api).Container(context.Background(), "c1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "x" || got.RootFS != "" || got.RootFSNote != noteNoPath || got.Env == nil || got.Mounts == nil || got.Tmpfs == nil || got.Networks == nil {
		t.Errorf("got %+v", got)
	}
}

func TestServiceContainerError(t *testing.T) {
	errGone := errors.New("no such container")
	_, err := NewService(&listAPI{inspectErr: errGone}).Container(context.Background(), "c1")
	if !errors.Is(err, errGone) || !strings.Contains(err.Error(), "c1") {
		t.Fatalf("err = %v", err)
	}
}

func TestServiceActions(t *testing.T) {
	tests := []struct {
		name   string
		run    func(*Service) error
		call   string
		opts   any
		prefix string
	}{
		{"start", func(s *Service) error { return s.Start(context.Background(), "c1") }, "start c1", client.ContainerStartOptions{}, "start c1: "},
		{"stop", func(s *Service) error { return s.Stop(context.Background(), "c1") }, "stop c1", client.ContainerStopOptions{}, "stop c1: "},
		{"restart", func(s *Service) error { return s.Restart(context.Background(), "c1") }, "restart c1", client.ContainerRestartOptions{}, "restart c1: "},
		{"remove", func(s *Service) error { return s.Remove(context.Background(), "c1", false) }, "remove c1", client.ContainerRemoveOptions{}, "remove c1: "},
		{"remove forced", func(s *Service) error { return s.Remove(context.Background(), "c1", true) }, "remove c1", client.ContainerRemoveOptions{Force: true}, "remove c1: "},
		{"remove volume", func(s *Service) error { return s.RemoveVolume(context.Background(), "data") }, "remove volume data", client.VolumeRemoveOptions{}, "remove volume data: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &listAPI{}
			if err := tt.run(NewService(api)); err != nil {
				t.Fatal(err)
			}
			if want := []any{tt.call, tt.opts}; !reflect.DeepEqual(api.calls, want) {
				t.Errorf("calls = %v, want %v", api.calls, want)
			}

			errDown := errors.New("daemon down")
			err := tt.run(NewService(&listAPI{actionErr: errDown}))
			if !errors.Is(err, errDown) || !strings.HasPrefix(err.Error(), tt.prefix) {
				t.Errorf("err = %v, want %q wrapping %v", err, tt.prefix, errDown)
			}
		})
	}
}
