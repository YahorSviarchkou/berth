package scenarios

import (
	"context"
	"fmt"
	"slices"

	"github.com/YahorSviarchkou/berth/internal/apps"
)

// Actions of a Dockerfile app run.
const (
	// AppUp builds the image and starts the container: Build & Run.
	AppUp = "app-up"
	// AppRebuild builds and recreates the container even when its
	// settings did not change: Rebuild & restart.
	AppRebuild = "app-rebuild"
	// AppStart and AppStop start and stop the container without building.
	AppStart = "app-start"
	AppStop  = "app-stop"
	// AppRemove removes the container and network, as compose down does.
	AppRemove = "app-remove"
)

var appActions = []string{AppUp, AppRebuild, AppStart, AppStop, AppRemove}

// AppRun says what a run of a Dockerfile app does.
type AppRun struct {
	Action string
	// RemoveImage also removes the app's image, with AppRemove.
	RemoveImage bool
	// After runs once the compose command has succeeded, to finish the
	// run: record the build, remove volumes. Its error fails the run.
	After func(ctx context.Context, line func(string)) error
}

// RunApp runs compose for Dockerfile app a with the spec Berth writes for
// it on stdin. It shares the one run per project with scenarios, under the
// app's name.
func (r *Runner) RunApp(a apps.App, run AppRun) (Run, error) {
	if !slices.Contains(appActions, run.Action) {
		return Run{}, fmt.Errorf("unknown app action: %s", run.Action)
	}
	if err := a.Normalize(); err != nil {
		return Run{}, err
	}
	spec, err := apps.Spec(a)
	if err != nil {
		return Run{}, err
	}
	p := a.Project()
	return r.start(Run{AppID: a.ID, Name: a.Name, Project: a.Name, Action: run.Action}, func(ctx context.Context, line func(string)) error {
		var err error
		switch run.Action {
		case AppUp, AppRebuild:
			if err := a.CheckFiles(); err != nil {
				return err
			}
			line(fmt.Sprintf("Building %s from %s", a.Image(), a.Dockerfile))
			err = r.compose.UpSpec(ctx, p, spec, run.Action == AppRebuild, line)
		case AppStart:
			err = r.compose.StartSpec(ctx, p, spec, line)
		case AppStop:
			err = r.compose.StopSpec(ctx, p, spec, line)
		case AppRemove:
			err = r.compose.DownSpec(ctx, p, spec, run.RemoveImage, line)
		}
		if err != nil || run.After == nil {
			return err
		}
		return run.After(ctx, line)
	})
}
