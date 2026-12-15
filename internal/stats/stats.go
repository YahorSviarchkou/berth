// Package stats reads container resource usage: one-shot samples for the
// containers list and a stream for the open container.
package stats

import (
	"context"
	"errors"
	"time"

	"github.com/moby/moby/client"
)

var errNotImplemented = errors.New("not implemented")

// Sample is the resource usage of one container at one moment. Byte counters
// are cumulative since the container started.
type Sample struct {
	ID         string    `json:"id"`
	CPUPercent float64   `json:"cpuPercent"`
	MemPercent float64   `json:"memPercent"`
	MemUsage   uint64    `json:"memUsage"`
	MemLimit   uint64    `json:"memLimit"`
	NetRx      uint64    `json:"netRx"`
	NetTx      uint64    `json:"netTx"`
	BlockRead  uint64    `json:"blockRead"`
	BlockWrite uint64    `json:"blockWrite"`
	OnlineCPUs int       `json:"onlineCpus"`
	Time       time.Time `json:"time"`
}

// API is the subset of *client.Client that Service uses; tests pass a fake.
type API interface {
	ContainerStats(ctx context.Context, containerID string, options client.ContainerStatsOptions) (client.ContainerStatsResult, error)
}

var _ API = (*client.Client)(nil)

// Service reads container stats.
type Service struct {
	api API
}

// NewService returns a Service that reads stats through api.
func NewService(api API) *Service {
	return &Service{api: api}
}

// Once takes one sample of each container in ids, a few requests at a time.
// Containers that fail are left out.
func (s *Service) Once(ctx context.Context, ids []string) []Sample {
	return nil
}

// Poll calls Once for the containers ids returns every interval and passes
// the samples to emit, until ctx is cancelled.
func (s *Service) Poll(ctx context.Context, interval time.Duration, ids func() []string, emit func([]Sample)) {
	<-ctx.Done()
}

// Stream passes each sample of container id to emit until ctx is cancelled
// or the stream ends.
func (s *Service) Stream(ctx context.Context, id string, emit func(Sample)) error {
	return errNotImplemented
}
