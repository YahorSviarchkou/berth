package docker

import (
	"context"
	"errors"
	"reflect"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

func projectLabels(p string) map[string]string {
	return map[string]string{ProjectLabel: p}
}

// containerLabels are the labels of a container compose created in p.
func containerLabels(p, oneoff string) map[string]string {
	return map[string]string{ProjectLabel: p, OneoffLabel: oneoff}
}

func projectAPI() *listAPI {
	return &listAPI{
		containers: client.ContainerListResult{Items: []container.Summary{
			{ID: "w1", Names: []string{"/shop-web-1"}, State: "running", Labels: containerLabels("shop", "False"), Mounts: []container.MountPoint{
				{Type: mount.TypeVolume, Name: "shop_data"},
				{Type: mount.TypeVolume, Name: anon},
				{Type: mount.TypeBind, Source: "/host"},
			}},
			// An orphan: its service is gone from the compose file.
			{ID: "o1", Names: []string{"/shop-old-1"}, State: "exited", Labels: containerLabels("shop", "False"), Mounts: []container.MountPoint{
				{Type: mount.TypeVolume, Name: "external"},
			}},
			{ID: "x1", Names: []string{"/blog-web-1"}, State: "running", Labels: containerLabels("blog", "False"), Mounts: []container.MountPoint{
				{Type: mount.TypeVolume, Name: "shop_data"},
				{Type: mount.TypeVolume, Name: anon2},
			}},
			{ID: "s1", Names: []string{"/tool"}, State: "exited", Mounts: []container.MountPoint{
				{Type: mount.TypeVolume, Name: anon},
			}},
			{ID: "r1", Names: []string{"/shop-web-run-1"}, State: "exited", Labels: containerLabels("shop", "True")},
			// docker run of an image compose built: the image's labels only.
			{ID: "h1", Names: []string{"/by-hand"}, State: "running", Labels: projectLabels("shop"), Mounts: []container.MountPoint{
				{Type: mount.TypeVolume, Name: "shop_cache"},
				{Type: mount.TypeVolume, Name: anon2},
			}},
		}},
		networks: client.NetworkListResult{Items: []network.Summary{
			{Network: network.Network{ID: "n1", Name: "shop_default", Labels: projectLabels("shop")}},
			{Network: network.Network{ID: "n2", Name: "shop_back", Labels: projectLabels("shop")}},
			{Network: network.Network{ID: "n3", Name: "bridge", Labels: projectLabels("shop")}},
			// The Engine filters by label; one it lets through is still skipped.
			{Network: network.Network{ID: "n4", Name: "blog_default", Labels: projectLabels("blog")}},
		}},
		volumes: client.VolumeListResult{Items: []volume.Volume{
			{Name: "shop_data", Labels: projectLabels("shop")},
			{Name: "shop_cache", Labels: projectLabels("shop")},
			{Name: "blog_data", Labels: projectLabels("blog")},
		}},
	}
}

func TestContainerProject(t *testing.T) {
	tests := []struct {
		name   string
		labels map[string]string
		want   string
	}{
		{"no labels", nil, ""},
		{"service container", containerLabels("shop", "False"), "shop"},
		{"compose run", containerLabels("shop", "True"), "shop"},
		{"docker run of a compose-built image", projectLabels("shop"), ""},
		{"pre_start hook", map[string]string{ProjectLabel: "shop", HookLabel: "pre_start"}, "shop"},
		{"oneoff label alone", map[string]string{OneoffLabel: "False"}, ""},
		{"hook label alone", map[string]string{HookLabel: "pre_start"}, ""},
	}
	for _, tt := range tests {
		if got := ContainerProject(tt.labels); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
		// Only the service's own container speaks for the service.
		if got, want := IsReplica(tt.labels), tt.name == "service container"; got != want {
			t.Errorf("%s: IsReplica = %v, want %v", tt.name, got, want)
		}
	}
}

func TestProjectResources(t *testing.T) {
	api := projectAPI()
	got, err := NewService(api).ProjectResources(context.Background(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	want := ProjectResources{
		Project: "shop",
		Containers: []ProjectContainer{
			{ID: "o1", Name: "shop-old-1", State: "exited", Volumes: []string{"external"}},
			{ID: "w1", Name: "shop-web-1", State: "running", Volumes: []string{"shop_data", anon}},
			{ID: "r1", Name: "shop-web-run-1", State: "exited", Volumes: []string{}},
		},
		Networks: []ProjectNetwork{
			{ID: "n2", Name: "shop_back"},
			{ID: "n1", Name: "shop_default"},
		},
		Volumes: []ProjectVolume{
			{Name: "shop_cache", UsedByOthers: []string{"by-hand"}},
			{Name: "shop_data", UsedByOthers: []string{"blog-web-1"}},
			{Name: anon, Anonymous: true, UsedByOthers: []string{"tool"}},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	byLabel := make(client.Filters).Add("label", ProjectLabel+"=shop")
	if len(api.networkOpts) != 1 || !reflect.DeepEqual(api.networkOpts[0].Filters, byLabel) {
		t.Errorf("network list options = %+v, want the project label filter", api.networkOpts)
	}
	if len(api.volumeOpts) != 1 || !reflect.DeepEqual(api.volumeOpts[0].Filters, byLabel) {
		t.Errorf("volume list options = %+v, want the project label filter", api.volumeOpts)
	}
}

func TestProjectResourcesEmpty(t *testing.T) {
	got, err := NewService(projectAPI()).ProjectResources(context.Background(), "none")
	if err != nil {
		t.Fatal(err)
	}
	// Empty lists, not null, for the frontend.
	if got.Containers == nil || got.Networks == nil || got.Volumes == nil || len(got.Containers)+len(got.Networks)+len(got.Volumes) != 0 {
		t.Errorf("got %+v, want empty lists", got)
	}
}

func TestProjectResourcesErrors(t *testing.T) {
	boom := errors.New("boom")
	if _, err := NewService(projectAPI()).ProjectResources(context.Background(), ""); err == nil {
		t.Error("empty project: want an error")
	}
	for name, api := range map[string]*listAPI{
		"containers": {containersErr: boom},
		"networks":   {networksErr: boom},
		"volumes":    {volumesErr: boom},
	} {
		if _, err := NewService(api).ProjectResources(context.Background(), "shop"); !errors.Is(err, boom) {
			t.Errorf("%s: err = %v, want boom", name, err)
		}
	}
}

func TestRemoveProject(t *testing.T) {
	api := projectAPI()
	// x1 and s1 are left out: they belong to others.
	err := NewService(api).RemoveProject(context.Background(), []string{"w1", "o1", "gone"}, []string{"n1", "n2"}, []string{"shop_data", anon})
	if err != nil {
		t.Fatal(err)
	}
	want := []any{
		client.ContainerListOptions{All: true},
		"stop w1", client.ContainerStopOptions{},
		"remove w1", client.ContainerRemoveOptions{},
		"remove o1", client.ContainerRemoveOptions{},
		"remove network n1", client.NetworkRemoveOptions{},
		"remove network n2", client.NetworkRemoveOptions{},
		"remove volume shop_data", client.VolumeRemoveOptions{},
		"remove volume " + anon, client.VolumeRemoveOptions{},
	}
	if !reflect.DeepEqual(api.calls, want) {
		t.Errorf("calls\n got  %v\n want %v", api.calls, want)
	}
}

func TestRemoveProjectKeepsVolumesNotListed(t *testing.T) {
	api := projectAPI()
	if err := NewService(api).RemoveProject(context.Background(), []string{"o1"}, nil, nil); err != nil {
		t.Fatal(err)
	}
	want := []any{
		client.ContainerListOptions{All: true},
		"remove o1", client.ContainerRemoveOptions{},
	}
	if !reflect.DeepEqual(api.calls, want) {
		t.Errorf("calls\n got  %v\n want %v", api.calls, want)
	}
	if len(api.networkOpts) != 0 {
		t.Error("listed networks with no network to remove")
	}
}

func TestRemoveProjectPartialFailure(t *testing.T) {
	api := projectAPI()
	api.failIDs = map[string]error{
		"w1":        errors.New("timeout"),
		"n1":        errors.New("network has active endpoints"),
		"n2":        cerrdefs.ErrNotFound.WithMessage("no such network"),
		"shop_data": errors.New("volume is in use"),
	}
	err := NewService(api).RemoveProject(context.Background(), []string{"w1", "o1"}, []string{"n1", "n2"}, []string{"shop_data", "shop_cache"})
	if err == nil {
		t.Fatal("want an error")
	}
	want := "could not remove container shop-web-1 (stop: timeout); network shop_default (network has active endpoints); volume shop_data (volume is in use)"
	if err.Error() != want {
		t.Errorf("err = %q\nwant  %q", err, want)
	}
	// A failed stop skips the removal of that container; the rest goes on.
	wantCalls := []any{
		client.ContainerListOptions{All: true},
		"stop w1", client.ContainerStopOptions{},
		"remove o1", client.ContainerRemoveOptions{},
		"remove network n1", client.NetworkRemoveOptions{},
		"remove network n2", client.NetworkRemoveOptions{},
		"remove volume shop_data", client.VolumeRemoveOptions{},
		"remove volume shop_cache", client.VolumeRemoveOptions{},
	}
	if !reflect.DeepEqual(api.calls, wantCalls) {
		t.Errorf("calls\n got  %v\n want %v", api.calls, wantCalls)
	}
}

func TestRemoveProjectListError(t *testing.T) {
	boom := errors.New("boom")
	api := projectAPI()
	api.containersErr = boom
	if err := NewService(api).RemoveProject(context.Background(), []string{"w1"}, []string{"n1"}, []string{"shop_data"}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if len(api.calls) != 1 {
		t.Errorf("acted after the list failed: %v", api.calls)
	}
}
