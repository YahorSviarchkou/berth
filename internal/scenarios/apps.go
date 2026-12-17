package scenarios

import (
	"context"
	"fmt"
	"slices"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
)

// Actions of a Dockerfile app run.
const (
	// AppUp builds the image and starts the container: Build & Run.
	AppUp = "app-up"
	// AppRebuild builds and recreates the container even when its
	// settings did not change: Rebuild & restart.
	AppRebuild = "app-rebuild"
	// AppBuild builds the image and creates no container: Build only, and
	// Build image in the ⋯ menu, which leaves a running container as it is.
	AppBuild = "app-build"
	// AppRunImage creates the container from the image that is there,
	// without building, and replaces a container of an older image: Run,
	// and Restart to use the new image.
	AppRunImage = "app-run"
	// AppStart and AppStop start and stop the container without building.
	AppStart = "app-start"
	AppStop  = "app-stop"
	// AppRemove removes the containers, networks and volumes the user
	// confirmed, and the image when asked.
	AppRemove = "app-remove"
)

var appActions = []string{AppUp, AppRebuild, AppBuild, AppRunImage, AppStart, AppStop, AppRemove}

// AppRun says what a run of a Dockerfile app does.
type AppRun struct {
	Action string
	// Steps does the work of AppStart, AppStop and AppRemove through the
	// Docker API, so they work once the build folder is gone. AppUp,
	// AppRebuild, AppBuild and AppRunImage run compose with the app's spec
	// instead.
	Steps func(ctx context.Context, line func(string)) error
	// After runs once the work has succeeded, to finish the run: record the
	// build. Its error fails the run.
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
	withSpec := slices.Contains([]string{AppUp, AppRebuild, AppBuild, AppRunImage}, run.Action)
	if !withSpec && run.Steps == nil {
		return Run{}, fmt.Errorf("app action %s needs its steps", run.Action)
	}
	var spec []byte
	if withSpec {
		var err error
		if spec, err = apps.Spec(a); err != nil {
			return Run{}, err
		}
	}
	return r.start(Run{AppID: a.ID, Name: a.Name, Project: a.Name, Action: run.Action}, func(ctx context.Context, line func(string)) error {
		var err error
		if withSpec {
			err = r.composeApp(ctx, a, run.Action, spec, line)
		} else {
			err = run.Steps(ctx, line)
		}
		if err != nil || run.After == nil {
			return err
		}
		return run.After(ctx, line)
	})
}

// composeApp runs a compose action of app a with its spec. Every one
// needs the build folder: compose reads the context, the Dockerfile and
// the env file even when it builds nothing.
func (r *Runner) composeApp(ctx context.Context, a apps.App, action string, spec []byte, line func(string)) error {
	if err := a.CheckFiles(); err != nil {
		return err
	}
	switch action {
	case AppBuild:
		line(fmt.Sprintf("Building %s from %s", a.Image(), a.Dockerfile))
		if err := r.compose.BuildSpec(ctx, a.Project(), spec, line); err != nil {
			return err
		}
		line("Built " + a.Image())
		return nil
	case AppRunImage:
		line(fmt.Sprintf("Running %s without building", a.Image()))
		return r.compose.UpSpec(ctx, a.Project(), spec, compose.UpOptions{NoBuild: true, Recreate: true}, line)
	default:
		line(fmt.Sprintf("Building %s from %s", a.Image(), a.Dockerfile))
		return r.compose.UpSpec(ctx, a.Project(), spec, compose.UpOptions{Recreate: action == AppRebuild}, line)
	}
}
