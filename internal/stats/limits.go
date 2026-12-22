package stats

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	// defaultCPUPeriod is the CFS period in microseconds the kernel uses
	// when a container sets a quota without one.
	defaultCPUPeriod = 100_000
	// maxCPUID bounds a cpuset range; no kernel numbers CPUs that high.
	maxCPUID = 1 << 16
	// inspectTimeout keeps a daemon that does not answer an inspect from
	// holding back the sample that waits for the limit.
	inspectTimeout = 2 * time.Second
	// streamRetry is how many samples of a stream, one per second, pass
	// between attempts to read a limit that failed to load.
	streamRetry = 5
)

// nearLimit is the one rule for "near its limit", for CPU and for memory:
// 90 % or more. An unknown limit (0) is never near.
func nearLimit(used, limit float64) bool {
	// Multiplied out, so the boundary itself is exact.
	return limit > 0 && used*10 >= limit*9
}

// cpuLimit returns how many cores hc lets a container use, the smallest of
// its limits, or 0 when it sets none.
func cpuLimit(hc *container.HostConfig) float64 {
	if hc == nil {
		return 0
	}
	limit := 0.0
	apply := func(cores float64) {
		if cores > 0 && (limit == 0 || cores < limit) {
			limit = cores
		}
	}
	apply(float64(hc.NanoCPUs) / 1e9)
	period := hc.CPUPeriod
	if period <= 0 {
		period = defaultCPUPeriod
	}
	// A quota of -1 means no limit.
	apply(float64(hc.CPUQuota) / float64(period))
	apply(float64(cpusetSize(hc.CpusetCpus)))
	return limit
}

// cpusetSize counts the CPUs of a cpuset list such as "0-2,5"; 0 when it is
// empty or not a valid list.
func cpusetSize(list string) int {
	if strings.TrimSpace(list) == "" {
		return 0
	}
	cpus := make(map[int]struct{})
	for part := range strings.SplitSeq(list, ",") {
		first, last, isRange := strings.Cut(part, "-")
		lo, err := strconv.Atoi(strings.TrimSpace(first))
		if err != nil {
			return 0
		}
		hi := lo
		if isRange {
			if hi, err = strconv.Atoi(strings.TrimSpace(last)); err != nil {
				return 0
			}
		}
		if lo < 0 || hi < lo || hi > maxCPUID {
			return 0
		}
		for cpu := lo; cpu <= hi; cpu++ {
			cpus[cpu] = struct{}{}
		}
	}
	return len(cpus)
}

// withCPULimit fills in the CPU maximum of s: limit cores, 0 for none, or
// the online cores when they are fewer.
func (s Sample) withCPULimit(limit float64) Sample {
	cores := float64(s.OnlineCPUs)
	if limit > 0 && (cores == 0 || limit < cores) {
		cores = limit
	}
	s.CPUMax = cores * 100
	s.CPUNear = nearLimit(s.CPUPercent, s.CPUMax)
	return s
}

// limitCache keeps the CPU limit of each container by the ID it was asked
// for: stats do not carry it, and it changes only with docker update.
type limitCache struct {
	mu    sync.Mutex
	cores map[string]float64
	// gen counts the forgets, so an inspect that was under way during one
	// does not store what it read before the change.
	gen uint64
}

func (c *limitCache) get(id string) (cores float64, gen uint64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cores, ok = c.cores[id]
	return cores, c.gen, ok
}

func (c *limitCache) put(id string, cores float64, gen uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.gen != gen {
		return
	}
	if c.cores == nil {
		c.cores = make(map[string]float64)
	}
	c.cores[id] = cores
}

// ForgetLimits drops the cached CPU limit of container id, by its full ID,
// after docker update or its removal, and every cached limit when id is
// empty. The next sample reads the limit again.
func (s *Service) ForgetLimits(id string) {
	c := &s.limits
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gen++
	if id == "" {
		clear(c.cores)
		return
	}
	for cached := range c.cores {
		// A caller may have asked by a short ID.
		if strings.HasPrefix(id, cached) {
			delete(c.cores, cached)
		}
	}
}

// limit returns the CPU limit of container id in cores, 0 for none, and
// inspects the container when the limit is not cached. A failure is not
// cached, so a later call tries again.
func (s *Service) limit(ctx context.Context, id string) (float64, error) {
	cores, gen, ok := s.limits.get(id)
	if ok {
		return cores, nil
	}
	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()
	res, err := s.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return 0, fmt.Errorf("inspect %s: %w", id, err)
	}
	cores = cpuLimit(res.Container.HostConfig)
	s.limits.put(id, cores, gen)
	return cores, nil
}
