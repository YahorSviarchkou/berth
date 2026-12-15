package docker

import (
	"context"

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
	images        client.ImageListResult
	imagesErr     error
	du            client.DiskUsageResult
	duErr         error
	duOpts        client.DiskUsageOptions
	volumes       client.VolumeListResult
	volumesErr    error
	actionErr     error
	// removeErrs fails ImageRemove for the given references only.
	removeErrs map[string]error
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

func (f *listAPI) ImageList(_ context.Context, o client.ImageListOptions) (client.ImageListResult, error) {
	f.calls = append(f.calls, o)
	return f.images, f.imagesErr
}

func (f *listAPI) DiskUsage(_ context.Context, o client.DiskUsageOptions) (client.DiskUsageResult, error) {
	f.duOpts = o
	return f.du, f.duErr
}

func (f *listAPI) VolumeList(context.Context, client.VolumeListOptions) (client.VolumeListResult, error) {
	return f.volumes, f.volumesErr
}

func (f *listAPI) ContainerStart(_ context.Context, id string, o client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.calls = append(f.calls, "start "+id, o)
	return client.ContainerStartResult{}, f.actionErr
}

func (f *listAPI) ContainerStop(_ context.Context, id string, o client.ContainerStopOptions) (client.ContainerStopResult, error) {
	f.calls = append(f.calls, "stop "+id, o)
	return client.ContainerStopResult{}, f.actionErr
}

func (f *listAPI) ContainerRestart(_ context.Context, id string, o client.ContainerRestartOptions) (client.ContainerRestartResult, error) {
	f.calls = append(f.calls, "restart "+id, o)
	return client.ContainerRestartResult{}, f.actionErr
}

func (f *listAPI) ContainerRemove(_ context.Context, id string, o client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.calls = append(f.calls, "remove "+id, o)
	return client.ContainerRemoveResult{}, f.actionErr
}

func (f *listAPI) ImageRemove(_ context.Context, id string, o client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	f.calls = append(f.calls, "remove image "+id, o)
	if err, ok := f.removeErrs[id]; ok {
		return client.ImageRemoveResult{}, err
	}
	return client.ImageRemoveResult{}, f.actionErr
}

func (f *listAPI) VolumeRemove(_ context.Context, name string, o client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	f.calls = append(f.calls, "remove volume "+name, o)
	return client.VolumeRemoveResult{}, f.actionErr
}
