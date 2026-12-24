package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/client"
)

// The types of cache records BuildKit keeps for itself; a clean-up that
// does not ask for all of them leaves them. The SDK has no names for them.
const (
	cacheInternal = "internal"
	cacheFrontend = "frontend"
)

// BuildCache measures the build cache of the Engine's own builder from
// system df. It is a request of its own, since the Engine sizes new cache
// records only when asked.
//
// The totals the Engine reports are not used: they count layers shared with
// images from API 1.52 on and leave them out before, and they count what
// CleanBuildCache leaves in place as reclaimable.
func (s *Service) BuildCache(ctx context.Context) (BuildCache, error) {
	du, err := s.api.DiskUsage(ctx, client.DiskUsageOptions{BuildCache: true, Verbose: true})
	if err != nil {
		return BuildCache{}, fmt.Errorf("measure the build cache: %w", err)
	}
	var c BuildCache
	for _, r := range du.BuildCache.Items {
		size := max(r.Size, 0)
		if r.Shared {
			c.Shared += size
			continue
		}
		c.Size += size
		if cleanable(r) {
			c.Unused += size
		}
	}
	return c, nil
}

// cleanable reports whether a clean-up without all removes r, as BuildKit
// decides it.
func cleanable(r build.CacheRecord) bool {
	return !r.InUse && !r.Shared && r.Type != cacheInternal && r.Type != cacheFrontend
}

// CleanBuildCache removes the unused build cache, as `docker builder prune`
// does, and returns the bytes freed. Records a running build uses stay, so
// it is safe during one.
//
// It does not offer all of the cache: what that adds is mostly shared with
// images, whose layers keep the disk space, though the Engine reports it as
// freed.
func (s *Service) CleanBuildCache(ctx context.Context) (int64, error) {
	res, err := s.api.BuildCachePrune(ctx, client.BuildCachePruneOptions{})
	if err != nil {
		return 0, fmt.Errorf("clean the build cache: %w", err)
	}
	return int64(res.Report.SpaceReclaimed), nil
}
