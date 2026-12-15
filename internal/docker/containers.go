package docker

import "context"

// Containers lists all containers, running and stopped.
func (s *Service) Containers(ctx context.Context) ([]Container, error) {
	return nil, errNotImplemented
}

// Container inspects one container for the details screen. Env values that
// look like secrets are marked by IsSecretEnv.
func (s *Service) Container(ctx context.Context, id string) (ContainerDetail, error) {
	return ContainerDetail{}, errNotImplemented
}

// Start starts a stopped container.
func (s *Service) Start(ctx context.Context, id string) error {
	return errNotImplemented
}

// Stop stops a running container with its own stop timeout.
func (s *Service) Stop(ctx context.Context, id string) error {
	return errNotImplemented
}

// Restart restarts a container.
func (s *Service) Restart(ctx context.Context, id string) error {
	return errNotImplemented
}

// Remove removes a container. A running container needs force, which the UI
// asks the user for.
func (s *Service) Remove(ctx context.Context, id string, force bool) error {
	return errNotImplemented
}
