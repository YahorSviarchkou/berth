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
	// AppRemove removes the containers, networks and volumes the user
	// confirmed, and the image when asked.
	AppRemove = "app-remove"
)

var appActions = []string{AppUp, AppRebuild, AppStart, AppStop, AppRemove}

// AppRun says what a run of a Dockerfile app does.
type AppRun struct {
	Action string
	// Steps does the work of AppStart, AppStop and AppRemove through the
	// Docker API, so they work once the build folder is gone. AppUp and
	// AppRebuild run compose with the app's spec instead.
	Steps func(ctx context.Context, line func(string)) error
	// After runs once the work has succeeded, to finish the run: record the
	// build, forget the app. Its error fails the run.
	After func(ctx context.Context, line func(string)) error
}

// RunApp runs an action of Dockerfile app a. It shares the one run per
// project with scenarios, under the app's name.
func (r *Runner) RunApp(a apps.App, run AppRun) (Run, error) {
	if !slices.Contains(appActions, run.Action) {
		return Run{}, fmt.Errorf("unknown app action: %s", run.Action)
	}
	if err := a.Normalize(); err != nil {
		return Run{}, err
	}
	build := run.Action == AppUp || run.Action == AppRebuild
	if !build && run.Steps == nil {
		return Run{}, fmt.Errorf("app action %s needs its steps", run.Action)
	}
	var spec []byte
	if build {
		var err error
		if spec, err = apps.Spec(a); err != nil {
			return Run{}, err
		}
	}
	return r.start(Run{AppID: a.ID, Name: a.Name, Project: a.Name, Action: run.Action}, func(ctx context.Context, line func(string)) error {
		var err error
		if build {
			if err := a.CheckFiles(); err != nil {
				return err
			}
			line(fmt.Sprintf("Building %s from %s", a.Image(), a.Dockerfile))
			err = r.compose.UpSpec(ctx, a.Project(), spec, run.Action == AppRebuild, line)
		} else {
			err = run.Steps(ctx, line)
		}
		if err != nil || run.After == nil {
			return err
		}
		return run.After(ctx, line)
	})
}
