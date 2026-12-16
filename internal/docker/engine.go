package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/client"
)

// Engine reads the Engine version and platform, and the storage driver from
// the system info.
func (s *Service) Engine(ctx context.Context) (Engine, error) {
	v, err := s.api.ServerVersion(ctx, client.ServerVersionOptions{})
	if err != nil {
		return Engine{}, fmt.Errorf("read docker version: %w", err)
	}
	info, err := s.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		return Engine{}, fmt.Errorf("read docker info: %w", err)
	}
	s.rememberHost(info.Info.OperatingSystem, info.Info.DockerRootDir)
	return Engine{
		Version:       v.Version,
		APIVersion:    v.APIVersion,
		OS:            v.Os,
		Arch:          v.Arch,
		Host:          s.api.DaemonHost(),
		StorageDriver: info.Info.Driver,
	}, nil
}
