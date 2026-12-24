// Package stats reads container resource usage: one-shot samples for the
// containers list and a stream for the open container.
package stats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// maxInFlight caps the containers one Once call reads at a time: each stats
// request takes about a second on the daemon side. The inspect that reads a
// container's CPU limit the first time runs in the same slot.
const maxInFlight = 4

// sampleTimeout bounds one container's sample in a round. The daemon needs
// one to two seconds for its two samples, and more on a busy machine; a
// request that never answers must not hold back the others for longer.
const sampleTimeout = 8 * time.Second

// Sample is the resource usage of one container at one moment. Byte counters
// are cumulative since the container started. CPU is in percent of one core:
// CPUMax is the most the container can use, its own CPU limit or the online
// cores, and CPUNear and MemNear say that usage is near the limit.
type Sample struct {
	ID         string    `json:"id"`
	CPUPercent float64   `json:"cpuPercent"`
	CPUMax     float64   `json:"cpuMax"`
	CPUNear    bool      `json:"cpuNear"`
	MemNear    bool      `json:"memNear"`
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

// fromResponse computes a Sample the way the docker CLI does for Linux
// containers, without the CPU maximum, which the response does not carry. id
// is the ID the caller asked for, which may be a short one.
func fromResponse(id string, r container.StatsResponse) Sample {
	s := Sample{
		ID:       id,
		MemLimit: r.MemoryStats.Limit,
		Time:     r.Read,
	}

	cpus := int(r.CPUStats.OnlineCPUs)
	if cpus == 0 {
		cpus = len(r.CPUStats.CPUUsage.PercpuUsage)
	}
	s.OnlineCPUs = cpus
	cpuDelta := float64(r.CPUStats.CPUUsage.TotalUsage) - float64(r.PreCPUStats.CPUUsage.TotalUsage)
	systemDelta := float64(r.CPUStats.SystemUsage) - float64(r.PreCPUStats.SystemUsage)
	// Without a previous sample (the first record of a stream) the deltas
	// would be the averages since the container started, not current load.
	hasPrevious := r.PreCPUStats.SystemUsage > 0
	if hasPrevious && cpuDelta > 0 && systemDelta > 0 {
		s.CPUPercent = cpuDelta / systemDelta * float64(cpus) * 100
	}

	// The page cache counts as used memory in the cgroup; the CLI leaves out
	// the inactive part of it. cgroup v1 names it total_inactive_file.
	inactive, ok := r.MemoryStats.Stats["total_inactive_file"]
	if !ok {
		inactive = r.MemoryStats.Stats["inactive_file"]
	}
	if r.MemoryStats.Usage > inactive {
		s.MemUsage = r.MemoryStats.Usage - inactive
	}
	if s.MemLimit > 0 {
		s.MemPercent = float64(s.MemUsage) / float64(s.MemLimit) * 100
	}
	s.MemNear = nearLimit(float64(s.MemUsage), float64(s.MemLimit))

	for _, n := range r.Networks {
		s.NetRx += n.RxBytes
		s.NetTx += n.TxBytes
	}
	for _, e := range r.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(e.Op) {
		case "read":
			s.BlockRead += e.Value
		case "write":
			s.BlockWrite += e.Value
		}
	}
	return s
}

// API is the subset of *client.Client that Service uses; tests pass a fake.
type API interface {
	ContainerStats(ctx context.Context, containerID string, options client.ContainerStatsOptions) (client.ContainerStatsResult, error)
	ContainerInspect(ctx context.Context, containerID string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
}

var _ API = (*client.Client)(nil)

// Service reads container stats.
type Service struct {
	api    API
	limits limitCache
}

// NewService returns a Service that reads stats through api.
func NewService(api API) *Service {
	return &Service{api: api}
}

// Once takes one sample of each container in ids, a few requests at a time,
// and returns them in the order of ids. Containers that fail or do not
// answer within sampleTimeout are left out; the result is never nil.
func (s *Service) Once(ctx context.Context, ids []string) []Sample {
	samples := make([]Sample, len(ids))
	ok := make([]bool, len(ids))
	sem := make(chan struct{}, maxInFlight)
	var wg sync.WaitGroup
	for i, id := range ids {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			sample, err := s.one(ctx, id)
			if err == nil {
				samples[i], ok[i] = sample, true
			}
		}()
	}
	wg.Wait()

	out := make([]Sample, 0, len(ids))
	for i := range samples {
		if ok[i] {
			out = append(out, samples[i])
		}
	}
	return out
}

func (s *Service) one(ctx context.Context, id string) (Sample, error) {
	ctx, cancel := context.WithTimeout(ctx, sampleTimeout)
	defer cancel()
	// IncludePreviousSample sends stream=false without one-shot: the daemon
	// waits for a second sample so precpu_stats is filled and CPU % works.
	res, err := s.api.ContainerStats(ctx, id, client.ContainerStatsOptions{IncludePreviousSample: true})
	if err != nil {
		return Sample{}, fmt.Errorf("stats of %s: %w", id, err)
	}
	defer res.Body.Close()
	var r container.StatsResponse
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return Sample{}, fmt.Errorf("decode stats of %s: %w", id, err)
	}
	// Without its limit the container is measured against the online cores;
	// the next round asks again.
	limit, _ := s.limit(ctx, id)
	return fromResponse(id, r).withCPULimit(limit), nil
}

// Poll calls Once for the containers ids returns, right away and then every
// interval, and passes every result to emit, until ctx is cancelled. An empty
// round, never nil, counts too: the frontend moves the ages in the containers
// list on with each round, also while nothing runs. A round that outlasts the
// interval delays the next one instead of overlapping it.
func (s *Service) Poll(ctx context.Context, interval time.Duration, ids func() []string, emit func([]Sample)) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		started := time.Now()
		if samples := s.Once(ctx, ids()); ctx.Err() == nil {
			emit(samples)
		}
		timer.Reset(max(interval-time.Since(started), 0))
	}
}

// Stream passes each sample of container id to emit until ctx is cancelled
// or the stream ends; both return nil. The first sample has no CPU %
// because the daemon sends no previous sample with it.
func (s *Service) Stream(ctx context.Context, id string, emit func(Sample)) error {
	res, err := s.api.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: true})
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fmt.Errorf("stream stats of %s: %w", id, err)
	}
	defer res.Body.Close()

	dec := json.NewDecoder(res.Body)
	wait := 0 // samples until the next attempt after a failed one
	for {
		var r container.StatsResponse
		if err := dec.Decode(&r); err != nil {
			if ctx.Err() != nil || errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("stream stats of %s: %w", id, err)
		}
		var limit float64
		if wait > 0 {
			wait--
		} else if limit, err = s.limit(ctx, id); err != nil {
			wait = streamRetry
		}
		emit(fromResponse(id, r).withCPULimit(limit))
	}
}
