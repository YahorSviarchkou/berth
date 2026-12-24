package docker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/client"
)

func TestServiceBuildCache(t *testing.T) {
	tests := []struct {
		name    string
		records []build.CacheRecord
		want    BuildCache
	}{
		{"none", nil, BuildCache{}},
		{"unused steps, cache mounts and sources", []build.CacheRecord{
			{Type: "regular", Size: 100},
			{Type: "exec.cachemount", Size: 20},
			{Type: "source.local", Size: 3},
		}, BuildCache{Size: 123, Unused: 123}},
		{"a running build keeps its records", []build.CacheRecord{
			{Type: "regular", Size: 100, InUse: true},
			{Type: "regular", Size: 5},
		}, BuildCache{Size: 105, Unused: 5}},
		{"layers of images count apart", []build.CacheRecord{
			{Type: "regular", Size: 1000, Shared: true},
			{Type: "regular", Size: 200, Shared: true, InUse: true},
			{Type: "regular", Size: 7},
		}, BuildCache{Size: 7, Unused: 7, Shared: 1200}},
		{"BuildKit's own records stay", []build.CacheRecord{
			{Type: "frontend", Size: 45},
			{Type: "internal", Size: 2},
			{Type: "regular", Size: 1},
		}, BuildCache{Size: 48, Unused: 1}},
		{"an unknown size counts as none", []build.CacheRecord{
			{Type: "regular", Size: -1},
			{Type: "regular", Size: 9},
		}, BuildCache{Size: 9, Unused: 9}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &listAPI{du: client.DiskUsageResult{BuildCache: client.BuildCacheDiskUsage{
				// What the Engine says is not what a clean-up frees.
				TotalSize: 9999, Reclaimable: 8888, Items: tt.records,
			}}}
			got, err := NewService(api).BuildCache(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
			if want := (client.DiskUsageOptions{BuildCache: true, Verbose: true}); api.duOpts != want {
				t.Errorf("DiskUsage options = %+v, want %+v", api.duOpts, want)
			}
		})
	}
}

func TestServiceBuildCacheError(t *testing.T) {
	errDown := errors.New("daemon down")
	if _, err := NewService(&listAPI{duErr: errDown}).BuildCache(context.Background()); !errors.Is(err, errDown) {
		t.Errorf("err = %v, want %v", err, errDown)
	}
}

func TestServiceCleanBuildCache(t *testing.T) {
	api := &listAPI{prune: client.BuildCachePruneResult{Report: build.CachePruneReport{SpaceReclaimed: 45_000_000}}}
	freed, err := NewService(api).CleanBuildCache(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if freed != 45_000_000 {
		t.Errorf("freed = %d, want 45000000", freed)
	}
	// Unused cache only: never All.
	if want := []any{"prune build cache", client.BuildCachePruneOptions{}}; !reflect.DeepEqual(api.calls, want) {
		t.Errorf("calls = %+v, want %+v", api.calls, want)
	}
}

func TestServiceCleanBuildCacheError(t *testing.T) {
	errDown := errors.New("daemon down")
	if _, err := NewService(&listAPI{actionErr: errDown}).CleanBuildCache(context.Background()); !errors.Is(err, errDown) {
		t.Errorf("err = %v, want %v", err, errDown)
	}
}
