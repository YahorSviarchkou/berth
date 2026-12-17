package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// eventFilesDropped carries the paths of files dropped onto the window;
// main.go registers its payload type.
const eventFilesDropped = "files:dropped"

// picker shows the native file dialogs. An empty path means cancelled.
type picker interface {
	pickFile(title string, filters []application.FileFilter) (string, error)
	pickFolder(title, dir string) (string, error)
}

// wailsPicker shows the dialogs of Wails, over the window.
type wailsPicker struct {
	app    *application.App
	window application.Window
}

// errDialogCancelled is how the Windows dialogs of Wails 3.1.0 report a
// cancel (internal cfd.ErrorCancelled); GTK returns no path instead.
const errDialogCancelled = "cancelled by user"

func (p wailsPicker) prompt(opts *application.OpenFileDialogOptions) (string, error) {
	opts.Window = p.window
	path, err := p.app.Dialog.OpenFileWithOptions(opts).PromptForSingleSelection()
	if err != nil {
		if err.Error() == errDialogCancelled {
			return "", nil
		}
		return "", fmt.Errorf("file dialog: %w", err)
	}
	return path, nil
}

func (p wailsPicker) pickFile(title string, filters []application.FileFilter) (string, error) {
	return p.prompt(&application.OpenFileDialogOptions{Title: title, CanChooseFiles: true, Filters: filters})
}

func (p wailsPicker) pickFolder(title, dir string) (string, error) {
	return p.prompt(&application.OpenFileDialogOptions{Title: title, CanChooseDirectories: true, CanCreateDirectories: true, Directory: dir})
}

// openFilters are the Open… dialog's filters. GTK matches the patterns
// case-sensitively.
var openFilters = []application.FileFilter{
	{DisplayName: "Compose files and Dockerfiles", Pattern: "*.yaml;*.yml;Dockerfile;dockerfile;*.Dockerfile;*.dockerfile;Dockerfile.*"},
	{DisplayName: "All files", Pattern: "*"},
}

// useWindow gives the App the window its dialogs open over, and passes
// files dropped onto it to the frontend as files:dropped events.
func (a *App) useWindow(app *application.App, window *application.WebviewWindow) {
	a.picker = wailsPicker{app: app, window: window}
	// TODO(linux): check on Ubuntu that dropping a file from Files onto the
	// window reaches Berth: WebKitGTK reports drops through GTK, not HTML.
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		if files := e.Context().DroppedFiles(); len(files) > 0 {
			a.emit(eventFilesDropped, files)
		}
	})
}

// composeFilters are the dialog filters of Open… in the scenario editor.
var composeFilters = []application.FileFilter{
	{DisplayName: "Compose files", Pattern: "*.yaml;*.yml"},
	{DisplayName: "All files", Pattern: "*"},
}

// OpenFile shows the file dialog for a compose file or a Dockerfile and
// opens what was chosen, as OpenPath does.
func (a *App) OpenFile(ctx context.Context) (scenarios.Opened, error) {
	return a.openPicked(ctx, "Open a compose file or a Dockerfile", openFilters, false)
}

// OpenComposeFile shows the file dialog for a compose file only, for the
// scenario editor; a Dockerfile is refused with a short message.
func (a *App) OpenComposeFile(ctx context.Context) (scenarios.Opened, error) {
	return a.openPicked(ctx, "Open a compose file", composeFilters, true)
}

func (a *App) openPicked(ctx context.Context, title string, filters []application.FileFilter, composeOnly bool) (scenarios.Opened, error) {
	if a.picker == nil {
		return scenarios.Opened{}, errors.New("no window to open the file dialog over")
	}
	path, err := a.picker.pickFile(title, filters)
	if err != nil || path == "" {
		return scenarios.Opened{}, err
	}
	if err := a.ready(); err != nil {
		return scenarios.Opened{}, err
	}
	return a.launcher.OpenPath(ctx, path, composeOnly)
}

// OpenPath opens a file dropped onto the window: a compose file's project
// is added to the opened projects, a Dockerfile gives a new app with the
// run form's defaults, saved only when the form is.
func (a *App) OpenPath(ctx context.Context, path string) (scenarios.Opened, error) {
	if err := a.ready(); err != nil {
		return scenarios.Opened{}, err
	}
	return a.launcher.OpenPath(ctx, path, false)
}

// KnownProjects returns the compose projects opened with Open…, by name.
func (a *App) KnownProjects() ([]compose.Project, error) {
	list, err := a.scenarios.Projects()
	if list == nil {
		list = []compose.Project{}
	}
	return list, err
}

// ForgetProject removes an opened project from the Projects screen; its
// scenarios and containers stay.
func (a *App) ForgetProject(name string) error {
	if name == "" {
		return errors.New("no project selected")
	}
	return a.scenarios.ForgetProject(name)
}

// Apps returns the Dockerfile apps by name, with their images and whether
// their Dockerfiles changed since the last build.
func (a *App) Apps() ([]scenarios.AppView, error) {
	if err := a.ready(); err != nil {
		return []scenarios.AppView{}, err
	}
	list, err := a.launcher.Apps()
	if list == nil {
		list = []scenarios.AppView{}
	}
	return list, err
}

// DockerfileInfo reads a Dockerfile for the run form: its stages with the
// ports they expose, its ARG names, and the .env next to it.
func (a *App) DockerfileInfo(path string) (apps.Info, error) {
	if !filepath.IsAbs(path) {
		return apps.Info{}, fmt.Errorf("%s is not an absolute path", path)
	}
	return apps.Inspect(path)
}

// SaveApp adds a Dockerfile app when its ID is empty, or replaces the one
// with its ID, and returns it as stored.
func (a *App) SaveApp(ctx context.Context, app apps.App) (apps.App, error) {
	if err := a.ready(); err != nil {
		return apps.App{}, err
	}
	return a.launcher.SaveApp(ctx, app)
}

// AppCommand returns the docker build and docker run commands equivalent
// to running app, for Show the command.
func (a *App) AppCommand(app apps.App) (string, error) {
	if err := app.Normalize(); err != nil {
		return "", err
	}
	return apps.Command(app), nil
}

// CheckPorts says which host ports of the run form are taken, leaving out
// app id's own. It never listens.
func (a *App) CheckPorts(ctx context.Context, id string, ports []apps.Port) ([]apps.PortWarning, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.launcher.CheckPorts(ctx, id, ports)
}

// AppStale reports whether app id's Dockerfile changed after its last
// successful build. The ⋯ menu asks when it opens; nothing watches files.
func (a *App) AppStale(id string) (bool, error) {
	app, err := a.scenarios.App(id)
	if err != nil {
		return false, err
	}
	return apps.Stale(app)
}

// RunApp runs app id: action is app-up (Build & Run), app-rebuild
// (Rebuild & restart), app-start or app-stop. It returns the ID of the run,
// whose output and end arrive as scenario:output and scenario:done events.
func (a *App) RunApp(ctx context.Context, id, action string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	r, err := a.launcher.RunApp(ctx, id, action)
	return r.ID, err
}

// AppResources returns what removing app id can delete, for the
// confirmation before RemoveApp.
func (a *App) AppResources(ctx context.Context, id string) (scenarios.AppResources, error) {
	if err := a.ready(); err != nil {
		return scenarios.AppResources{}, err
	}
	return a.launcher.AppResources(ctx, id)
}

// RemoveApp removes exactly what the confirmation showed and the user kept,
// after checking that each item is app id's. It returns the ID of the run,
// as RunApp does.
func (a *App) RemoveApp(ctx context.Context, id string, sel scenarios.AppRemoval) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	for _, list := range [][]string{sel.ContainerIDs, sel.NetworkIDs, sel.VolumeNames} {
		if slices.Contains(list, "") {
			return "", errors.New("an empty name or ID was passed")
		}
	}
	r, err := a.launcher.RemoveApp(ctx, id, sel)
	return r.ID, err
}

// DeleteApp forgets app id without touching Docker, for an app that has
// nothing on Docker. The frontend confirms first.
func (a *App) DeleteApp(id string) error {
	if id == "" {
		return errors.New("no app selected")
	}
	return a.scenarios.DeleteApp(id)
}

// PickFolder shows the folder dialog, starting in dir, and returns the
// folder chosen, or "" when cancelled.
func (a *App) PickFolder(title, dir string) (string, error) {
	if a.picker == nil {
		return "", errors.New("no window to open the folder dialog over")
	}
	return a.picker.pickFolder(title, dir)
}
