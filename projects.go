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
	pickFile(title, dir string, filters []application.FileFilter) (string, error)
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

func (p wailsPicker) pickFile(title, dir string, filters []application.FileFilter) (string, error) {
	return p.prompt(&application.OpenFileDialogOptions{Title: title, CanChooseFiles: true, Filters: filters, Directory: dir})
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

// useWindow gives the App the window its dialogs open over and whose focus
// decides how a notice shows, and passes files dropped onto it to the
// frontend as files:dropped events.
func (a *App) useWindow(app *application.App, window *application.WebviewWindow) {
	a.picker = wailsPicker{app: app, window: window}
	a.hasFocus = window.IsFocused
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
	path, err := a.picker.pickFile(title, "", filters)
	if err != nil || path == "" {
		return scenarios.Opened{}, err
	}
	if err := a.ready(); err != nil {
		return scenarios.Opened{}, err
	}
	return a.launcher.OpenPath(ctx, path, composeOnly)
}

// OpenPath opens a file dropped onto the window: a compose file gives its
// project, which KeepProject keeps, a Dockerfile a new app with the run
// form's defaults, saved only when the form is.
func (a *App) OpenPath(ctx context.Context, path string) (scenarios.Opened, error) {
	if err := a.ready(); err != nil {
		return scenarios.Opened{}, err
	}
	return a.launcher.OpenPath(ctx, path, false)
}

// OpenedProjects returns the compose projects opened with Open…, by name.
// It reads only the store, so it works while Docker is down.
func (a *App) OpenedProjects() ([]compose.Project, error) {
	list, err := a.scenarios.OpenedProjects()
	if list == nil {
		list = []compose.Project{}
	}
	return list, err
}

// KeepProject keeps a compose project opened with Open… on the Projects
// screen; it replaces a kept one of the same name.
func (a *App) KeepProject(project compose.Project) error {
	return a.scenarios.KeepProject(project)
}

// ForgetProject removes an opened project and its scenarios ids, exactly
// those the confirmation listed, from Berth; containers stay as they are.
// It refuses while a run of the project is going.
func (a *App) ForgetProject(name string, ids []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	return a.launcher.ForgetProject(name, ids)
}

// Apps returns the Dockerfile apps by name, with their images and whether
// their Dockerfiles changed since the last build. It reads only the store,
// so it works while Docker is down.
func (a *App) Apps() ([]scenarios.AppView, error) {
	list, err := scenarios.AppViews(a.scenarios)
	if list == nil {
		list = []scenarios.AppView{}
	}
	return list, err
}

// ProjectFolders places the folders of the Projects screen's items under
// their repositories, for its folder view. It reads only the file system,
// so it works while Docker is down.
func (a *App) ProjectFolders(dirs []string) []scenarios.Placement {
	return a.folders.Place(dirs)
}

// MissingFiles says for each of projects, in order, which folder or compose
// file a run of it would miss, "" when they are there. It reads only the
// file system, so it works while Docker is down.
func (a *App) MissingFiles(projects []compose.Project) []string {
	return a.fileCheck.MissingFiles(projects)
}

// DockerfileInfo reads a Dockerfile for the run form: its stages with the
// ports they expose, its ARG names, and the nearest .env to suggest.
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
// to running app, for Show the command; buildOnly gives docker build
// alone, as Build only does.
func (a *App) AppCommand(app apps.App, buildOnly bool) (string, error) {
	if err := app.Normalize(); err != nil {
		return "", err
	}
	if buildOnly {
		return apps.BuildCommand(app), nil
	}
	return apps.Command(app), nil
}

// AppImage returns app id's image and whether its container runs an older
// one, for its ⋯ menu and Run. Nothing watches the image.
func (a *App) AppImage(ctx context.Context, id string) (scenarios.AppImage, error) {
	if err := a.ready(); err != nil {
		return scenarios.AppImage{}, err
	}
	return a.launcher.AppImage(ctx, id)
}

// Dockerfiles lists the Dockerfiles in the build context dir and its
// subfolders for the run form, with current, the app's own, among them.
func (a *App) Dockerfiles(dir, current string) (apps.DockerfileChoices, error) {
	return a.launcher.Dockerfiles(dir, current)
}

// dockerfileFilters are the filters of Other file… for a Dockerfile. GTK
// matches the patterns case-sensitively.
var dockerfileFilters = []application.FileFilter{
	{DisplayName: "Dockerfiles", Pattern: "Dockerfile;dockerfile;Dockerfile.*;dockerfile.*;*.Dockerfile;*.dockerfile"},
	{DisplayName: "All files", Pattern: "*"},
}

// PickDockerfile shows the file dialog for a Dockerfile, starting in dir,
// and returns the file chosen, or "" when cancelled.
func (a *App) PickDockerfile(dir string) (string, error) {
	if a.picker == nil {
		return "", errors.New("no window to open the file dialog over")
	}
	return a.picker.pickFile("Choose a Dockerfile", dir, dockerfileFilters)
}

// envFileFilters are the filters of the env file dialog.
var envFileFilters = []application.FileFilter{
	{DisplayName: "Env files", Pattern: ".env;.env.*;*.env"},
	{DisplayName: "All files", Pattern: "*"},
}

// PickEnvFile shows the file dialog for an env file, starting in dir, and
// returns the file chosen, or "" when cancelled.
func (a *App) PickEnvFile(dir string) (string, error) {
	if a.picker == nil {
		return "", errors.New("no window to open the file dialog over")
	}
	return a.picker.pickFile("Choose an env file", dir, envFileFilters)
}

// ReadEnvFile reads an env file for the run form's preview: its variables,
// secrets marked, and the first line it cannot read.
func (a *App) ReadEnvFile(path string) (apps.EnvFilePreview, error) {
	return apps.ReadEnvFile(path)
}

// CheckPorts says which host ports of the run form are taken, leaving out
// app id's own. It never listens.
func (a *App) CheckPorts(ctx context.Context, id string, ports []apps.Port) ([]apps.PortWarning, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.launcher.CheckPorts(ctx, id, ports)
}

// AppStale reports whether app id's Dockerfile or build settings changed
// after its last successful build. The ⋯ menu asks when it opens; nothing
// watches files.
func (a *App) AppStale(id string) (bool, error) {
	app, err := a.scenarios.App(id)
	if err != nil {
		return false, err
	}
	return apps.Stale(app)
}

// RunApp runs app id: action is app-up (Build & Run), app-rebuild
// (Rebuild & restart), app-build (Build only), app-run (Run the built
// image), app-start or app-stop. It returns the ID of the run,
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
