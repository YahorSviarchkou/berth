// Package logs streams and exports container logs.
package logs

import (
	"context"
	"errors"
	"io"

	"github.com/moby/moby/client"
)

var errNotImplemented = errors.New("not implemented")

// Line is one log line. Seq grows by one per line of a stream, so the
// frontend can key and order lines.
type Line struct {
	Seq uint64 `json:"seq"`
	// Stream is "stdout" or "stderr".
	Stream string `json:"stream"`
	// Time is the Docker timestamp in RFC 3339 with nanoseconds.
	Time string `json:"time"`
	Text string `json:"text"`
	// Level is the level found by ParseLevel, empty when none.
	Level string `json:"level"`
}

// ParseLevel finds the log level in a line of text ("error", "warn",
// "info", "debug"), or returns "" when there is none.
func ParseLevel(text string) string {
	return ""
}

// API is the subset of *client.Client that Service uses; tests pass a fake.
type API interface {
	ContainerInspect(ctx context.Context, containerID string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
	ContainerLogs(ctx context.Context, containerID string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error)
}

var _ API = (*client.Client)(nil)

// Service follows and exports container logs.
type Service struct {
	api API
}

// NewService returns a Service that reads logs through api.
func NewService(api API) *Service {
	return &Service{api: api}
}

// Follow passes the last tail lines of container id to emit, then new lines
// in batches as they arrive, until ctx is cancelled or the container stops.
func (s *Service) Follow(ctx context.Context, id string, tail int, emit func([]Line)) error {
	return errNotImplemented
}

// Export writes the whole log of container id to w, read again from Docker
// rather than from the ring buffer.
func (s *Service) Export(ctx context.Context, id string, w io.Writer) error {
	return errNotImplemented
}
