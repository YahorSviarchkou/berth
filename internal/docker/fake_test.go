package docker

import (
	"context"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/client"
)

// listAPI fakes the list, inspect and action calls; like fakeAPI it panics
// on calls a test did not expect.
type listAPI struct {
	API
	containers    client.ContainerListResult
	containersErr error
	inspect       client.ContainerInspectResult
	inspectErr    error
	info          client.SystemInfoResult
	infoErr       error
	infoCalls     int
	images        client.ImageListResult
	imagesErr     error
	// identityErr fails the image lists that ask for identities, as the
	// client does before API 1.54.
	identityErr error
	du          client.DiskUsageResult
	duErr       error
	duOpts      client.DiskUsageOptions
	prune       client.BuildCachePruneResult
	volumes     client.VolumeListResult
	volumesErr  error
	volumeOpts  []client.VolumeListOptions
	networks    client.NetworkListResult
	networksErr error
	networkOpts []client.NetworkListOptions
	actionErr   error
	// failIDs fails the actions on the given container, network or volume
	// IDs only, with the error stored for each.
	failIDs map[string]error
	// removeErrs fails ImageRemove for the given references only.
	removeErrs map[string]error
	// imageRefs maps the references ImageInspect knows, tags and IDs, to
	// image IDs; ImageRemove deletes a tag from it, and the image with its
	// last tag unless keepImage is set (dependent child images).
	imageRefs map[string]string
	keepImage bool
	// inspected records the references passed to ImageInspect.
	inspected []string
	// calls records list options, and each action as "method id" followed
	// by its options.
	calls []any
}

func (f *listAPI) ContainerList(_ context.Context, o client.ContainerListOptions) (client.ContainerListResult, error) {
	f.calls = append(f.calls, o)
	return f.containers, f.containersErr
}

func (f *listAPI) ContainerInspect(context.Context, string, client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	return f.inspect, f.inspectErr
}

func (f *listAPI) ServerVersion(context.Context, client.ServerVersionOptions) (client.ServerVersionResult, error) {
	return client.ServerVersionResult{}, nil
}

func (f *listAPI) DaemonHost() string { return "" }

func (f *listAPI) Info(context.Context, client.InfoOptions) (client.SystemInfoResult, error) {
	f.infoCalls++
	return f.info, f.infoErr
}

func (f *listAPI) ImageList(_ context.Context, o client.ImageListOptions) (client.ImageListResult, error) {
	f.calls = append(f.calls, o)
	if o.Identity && f.identityErr != nil {
		return client.ImageListResult{}, f.identityErr
	}
	return f.images, f.imagesErr
}

func (f *listAPI) ImageInspect(_ context.Context, ref string, _ ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	f.inspected = append(f.inspected, ref)
	id, ok := f.imageRefs[ref]
	if !ok {
		return client.ImageInspectResult{}, cerrdefs.ErrNotFound.WithMessage("No such image: " + ref)
	}
	return client.ImageInspectResult{InspectResponse: image.InspectResponse{ID: id}}, nil
}

func (f *listAPI) DiskUsage(_ context.Context, o client.DiskUsageOptions) (client.DiskUsageResult, error) {
	f.duOpts = o
	return f.du, f.duErr
}

func (f *listAPI) BuildCachePrune(_ context.Context, o client.BuildCachePruneOptions) (client.BuildCachePruneResult, error) {
	f.calls = append(f.calls, "prune build cache", o)
	return f.prune, f.actionErr
}

func (f *listAPI) VolumeList(_ context.Context, o client.VolumeListOptions) (client.VolumeListResult, error) {
	f.volumeOpts = append(f.volumeOpts, o)
	return f.volumes, f.volumesErr
}

func (f *listAPI) NetworkList(_ context.Context, o client.NetworkListOptions) (client.NetworkListResult, error) {
	f.networkOpts = append(f.networkOpts, o)
	return f.networks, f.networksErr
}

func (f *listAPI) NetworkRemove(_ context.Context, id string, o client.NetworkRemoveOptions) (client.NetworkRemoveResult, error) {
	f.calls = append(f.calls, "remove network "+id, o)
	return client.NetworkRemoveResult{}, f.errFor(id)
}

// errFor is the error an action on id returns: its own from failIDs, else
// actionErr.
func (f *listAPI) errFor(id string) error {
	if err, ok := f.failIDs[id]; ok {
		return err
	}
	return f.actionErr
}

func (f *listAPI) ContainerStart(_ context.Context, id string, o client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.calls = append(f.calls, "start "+id, o)
	return client.ContainerStartResult{}, f.actionErr
}

func (f *listAPI) ContainerStop(_ context.Context, id string, o client.ContainerStopOptions) (client.ContainerStopResult, error) {
	f.calls = append(f.calls, "stop "+id, o)
	return client.ContainerStopResult{}, f.errFor(id)
}

func (f *listAPI) ContainerRestart(_ context.Context, id string, o client.ContainerRestartOptions) (client.ContainerRestartResult, error) {
	f.calls = append(f.calls, "restart "+id, o)
	return client.ContainerRestartResult{}, f.actionErr
}

func (f *listAPI) ContainerRemove(_ context.Context, id string, o client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.calls = append(f.calls, "remove "+id, o)
	return client.ContainerRemoveResult{}, f.errFor(id)
}

func (f *listAPI) ImageRemove(_ context.Context, id string, o client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	f.calls = append(f.calls, "remove image "+id, o)
	if err, ok := f.removeErrs[id]; ok {
		return client.ImageRemoveResult{}, err
	}
	if f.actionErr == nil {
		f.untag(id)
	}
	return client.ImageRemoveResult{}, f.actionErr
}

func (f *listAPI) untag(ref string) {
	img, ok := f.imageRefs[ref]
	if !ok {
		return
	}
	delete(f.imageRefs, ref)
	for r, i := range f.imageRefs {
		if i == img && r != img {
			return // another tag remains
		}
	}
	if !f.keepImage {
		delete(f.imageRefs, img)
	}
}

func (f *listAPI) VolumeRemove(_ context.Context, name string, o client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	f.calls = append(f.calls, "remove volume "+name, o)
	return client.VolumeRemoveResult{}, f.errFor(name)
}
