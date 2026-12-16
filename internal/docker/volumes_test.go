package docker

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

const anon = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const anon2 = "00000000000000000000000000000000000000000000000000000000000000ff"

func volumeContainers() client.ContainerListResult {
	return client.ContainerListResult{Items: []container.Summary{
		{Names: []string{"/web"}, Mounts: []container.MountPoint{
			{Type: mount.TypeVolume, Name: "data"},
			{Type: mount.TypeBind, Name: "", Source: "/host"},
		}},
		{Names: []string{"/app"}, Mounts: []container.MountPoint{
			{Type: mount.TypeVolume, Name: "data"},
			{Type: mount.TypeVolume, Name: anon},
		}},
	}}
}

func TestServiceVolumes(t *testing.T) {
	api := &listAPI{
		volumes: client.VolumeListResult{Items: []volume.Volume{
			{Name: "data", Driver: "local", Mountpoint: "/var/lib/docker/volumes/data/_data", CreatedAt: "2026-12-16T10:00:00Z", Labels: map[string]string{"a": "b"}},
			{Name: anon, Driver: "local"},
			{Name: "cache", Driver: "local"},
			// Sorts before anon by name, after the named volumes.
			{Name: anon2, Driver: "local"},
			{Name: "zeta", Driver: "local"},
		}},
		containers: volumeContainers(),
	}
	got, err := NewService(api).Volumes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Volume{
		{Name: "cache", Driver: "local", Size: -1, Labels: map[string]string{}, UsedBy: []string{}},
		{Name: "data", Driver: "local", Mountpoint: "/var/lib/docker/volumes/data/_data", Created: "2026-12-16T10:00:00Z", Size: -1, Labels: map[string]string{"a": "b"}, UsedBy: []string{"app", "web"}},
		{Name: "zeta", Driver: "local", Size: -1, Labels: map[string]string{}, UsedBy: []string{}},
		{Name: anon2, Driver: "local", Size: -1, Labels: map[string]string{}, Anonymous: true, UsedBy: []string{}},
		{Name: anon, Driver: "local", Size: -1, Labels: map[string]string{}, Anonymous: true, UsedBy: []string{"app"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestServiceVolumesErrors(t *testing.T) {
	errDown := errors.New("daemon down")
	tests := []struct {
		name string
		api  *listAPI
	}{
		{"list fails", &listAPI{volumesErr: errDown}},
		{"containers fail", &listAPI{containersErr: errDown}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewService(tt.api).Volumes(context.Background()); !errors.Is(err, errDown) {
				t.Errorf("err = %v, want %v", err, errDown)
			}
		})
	}
}

func TestServiceVolumeSizes(t *testing.T) {
	api := &listAPI{
		du: client.DiskUsageResult{Volumes: client.VolumesDiskUsage{Items: []volume.Volume{
			{Name: "data", UsageData: &volume.UsageData{Size: 4096, RefCount: 2}},
			{Name: "empty", UsageData: &volume.UsageData{Size: 0, RefCount: 0}},
			{Name: anon, UsageData: &volume.UsageData{Size: -1, RefCount: -1}},
			{Name: "cache"},
		}}},
	}
	got, err := NewService(api).VolumeSizes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"data": 4096, "empty": 0, anon: -1, "cache": -1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	if want := (client.DiskUsageOptions{Volumes: true, Verbose: true}); api.duOpts != want {
		t.Errorf("DiskUsage options = %+v, want %+v", api.duOpts, want)
	}
}

func TestServiceVolumeSizesError(t *testing.T) {
	errDown := errors.New("system df is busy")
	if _, err := NewService(&listAPI{duErr: errDown}).VolumeSizes(context.Background()); !errors.Is(err, errDown) {
		t.Errorf("err = %v, want %v", err, errDown)
	}
}

func TestIsAnonymousVolume(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{anon, true},
		{strings.ToUpper(anon), false},
		{anon[:63], false},
		{anon + "0", false},
		{strings.Replace(anon, "0", "g", 1), false},
		{"berth-dev_uploads", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsAnonymousVolume(tt.name); got != tt.want {
			t.Errorf("IsAnonymousVolume(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}
