package docker

import "context"

// Images lists all images, with the containers that use each one.
func (s *Service) Images(ctx context.Context) ([]Image, error) {
	return nil, errNotImplemented
}

// RemoveImage removes one image by ID.
func (s *Service) RemoveImage(ctx context.Context, id string) error {
	return errNotImplemented
}
