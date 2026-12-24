// Package docker lists containers, images and volumes and runs actions on
// them through the Docker SDK. It turns SDK types into the DTOs the frontend
// receives.
package docker

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/moby/moby/client"
)

// API is the subset of *client.Client that Service uses; tests pass a fake.
type API interface {
	DaemonHost() string
	Ping(ctx context.Context, options client.PingOptions) (client.PingResult, error)
	ServerVersion(ctx context.Context, options client.ServerVersionOptions) (client.ServerVersionResult, error)
	Info(ctx context.Context, options client.InfoOptions) (client.SystemInfoResult, error)
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
	ContainerInspect(ctx context.Context, containerID string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
	ContainerStart(ctx context.Context, containerID string, options client.ContainerStartOptions) (client.ContainerStartResult, error)
	ContainerStop(ctx context.Context, containerID string, options client.ContainerStopOptions) (client.ContainerStopResult, error)
	ContainerRestart(ctx context.Context, containerID string, options client.ContainerRestartOptions) (client.ContainerRestartResult, error)
	ContainerRemove(ctx context.Context, containerID string, options client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
	ImageList(ctx context.Context, options client.ImageListOptions) (client.ImageListResult, error)
	ImageInspect(ctx context.Context, imageID string, inspectOpts ...client.ImageInspectOption) (client.ImageInspectResult, error)
	ImageRemove(ctx context.Context, imageID string, options client.ImageRemoveOptions) (client.ImageRemoveResult, error)
	VolumeList(ctx context.Context, options client.VolumeListOptions) (client.VolumeListResult, error)
	VolumeRemove(ctx context.Context, volumeID string, options client.VolumeRemoveOptions) (client.VolumeRemoveResult, error)
	NetworkList(ctx context.Context, options client.NetworkListOptions) (client.NetworkListResult, error)
	NetworkRemove(ctx context.Context, networkID string, options client.NetworkRemoveOptions) (client.NetworkRemoveResult, error)
	DiskUsage(ctx context.Context, options client.DiskUsageOptions) (client.DiskUsageResult, error)
	BuildCachePrune(ctx context.Context, options client.BuildCachePruneOptions) (client.BuildCachePruneResult, error)
}

var _ API = (*client.Client)(nil)

// Connect creates a Docker client from the environment (DOCKER_HOST and
// friends), else from the current Docker context, else for the platform
// default socket. It does not contact the daemon: an unreachable Engine
// shows up on the first call.
func Connect() (*client.Client, error) {
	home, _ := os.UserHomeDir()
	if host := contextHost(os.Getenv, home); host != "" {
		cli, err := client.New(client.FromEnv, client.WithHost(host))
		if err == nil {
			return cli, nil
		}
		// An endpoint the SDK cannot reach, such as ssh://, falls back to
		// the default; the footer shows which Engine Berth talks to.
		log.Printf("docker context endpoint %s: %v; using the default", host, err)
	}
	cli, err := client.New(client.FromEnv)
	if err != nil {
		return nil, fmt.Errorf("connect to docker: %w", err)
	}
	return cli, nil
}

// Service reads lists from the Engine and runs container, image and volume
// actions.
type Service struct {
	api API

	mu        sync.Mutex
	host      engineHost
	hostKnown bool
}

// NewService returns a Service that talks to the Engine through api.
func NewService(api API) *Service {
	return &Service{api: api}
}

// Host returns the Engine endpoint the client talks to, such as
// unix:///var/run/docker.sock.
func (s *Service) Host() string {
	return s.api.DaemonHost()
}
