package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// eventFilesDropped carries the paths of files dropped onto the window;
// main.go registers its payload type.
const eventFilesDropped = "files:dropped"

// Kinds of file Open… tells apart.
const (
	kindCompose    = "compose"
	kindDockerfile = "dockerfile"
)

// Opened is what Open… found in a file. Kind is empty when the dialog was
// cancelled.
type Opened struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	// Project is the compose project of a compose file, as it was added to
	// the opened projects.
	Project compose.Project `json:"project"`
	// App is a new Dockerfile app with the run form's defaults, not saved
	// yet; Info is what the form shows about its Dockerfile.
	App  apps.App  `json:"app"`
	Info apps.Info `json:"info"`
}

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

// OpenFile shows the file dialog for a compose file or a Dockerfile and
// opens what was chosen, as OpenPath does.
func (a *App) OpenFile(ctx context.Context) (Opened, error) {
	if a.picker == nil {
		return Opened{}, errors.New("no window to open the file dialog over")
	}
	path, err := a.picker.pickFile("Open a compose file or a Dockerfile", openFilters)
	if err != nil || path == "" {
		return Opened{}, err
	}
	return a.OpenPath(ctx, path)
}

// OpenPath tells a compose file from a Dockerfile. A compose file's
// project is added to the opened projects; a Dockerfile gives a new app
// with the run form's defaults, saved only when the form is.
func (a *App) OpenPath(ctx context.Context, path string) (Opened, error) {
	if err := a.ready(); err != nil {
		return Opened{}, err
	}
	if !filepath.IsAbs(path) {
		return Opened{}, fmt.Errorf("%s is not an absolute path", path)
	}
	path = filepath.Clean(path)
	data, err := apps.ReadFile(path)
	if err != nil {
		return Opened{}, err
	}
	if apps.IsDockerfileName(filepath.Base(path)) {
		return a.openDockerfile(ctx, path)
	}
	p, cerr := a.compose.ProjectFromFile(ctx, path)
	if cerr == nil {
		p, err = a.scenarios.AddProject(p)
		if err != nil {
			return Opened{}, err
		}
		return Opened{Kind: kindCompose, Path: path, Project: p}, nil
	}
	if errors.Is(cerr, compose.ErrNoCLI) || ctx.Err() != nil {
		return Opened{}, cerr
	}
	if apps.LooksLikeDockerfile(data) {
		return a.openDockerfile(ctx, path)
	}
	return Opened{}, fmt.Errorf("%s is neither a compose file nor a Dockerfile: %w", filepath.Base(path), cerr)
}

func (a *App) openDockerfile(ctx context.Context, path string) (Opened, error) {
	info, err := apps.Inspect(path)
	if err != nil {
		return Opened{}, err
	}
	taken, err := a.takenNames(ctx)
	if err != nil {
		return Opened{}, err
	}
	draft := apps.Draft(path, info, func(name string) bool { return slices.Contains(taken, name) })
	return Opened{Kind: kindDockerfile, Path: path, App: draft, Info: info}, nil
}

// takenNames are the project names a new app must not take: compose
// projects on Docker, opened projects, projects of scenarios and apps.
func (a *App) takenNames(ctx context.Context) ([]string, error) {
	var names []string
	labels, err := a.containerLabels(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range labels {
		if p := l["com.docker.compose.project"]; p != "" {
			names = append(names, p)
		}
	}
	known, err := a.scenarios.Projects()
	if err != nil {
		return nil, err
	}
	for _, p := range known {
		names = append(names, p.Name)
	}
	list, err := a.scenarios.List()
	if err != nil {
		return nil, err
	}
	for _, sc := range list {
		names = append(names, sc.Project.Name)
	}
	all, err := a.scenarios.Apps()
	if err != nil {
		return nil, err
	}
	for _, app := range all {
		names = append(names, app.Name)
	}
	return names, nil
}

func (a *App) containerLabels(ctx context.Context) ([]map[string]string, error) {
	cs, err := a.docker.Containers(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]string, len(cs))
	for i, c := range cs {
		out[i] = c.Labels
	}
	return out, nil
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

// Apps returns the Dockerfile apps, by name.
func (a *App) Apps() ([]apps.App, error) {
	list, err := a.scenarios.Apps()
	if list == nil {
		list = []apps.App{}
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
// with its ID, and returns it as stored. A name a compose project on
// Docker already has is refused.
func (a *App) SaveApp(ctx context.Context, app apps.App) (apps.App, error) {
	if err := a.ready(); err != nil {
		return apps.App{}, err
	}
	if err := app.Normalize(); err != nil {
		return apps.App{}, err
	}
	if err := a.checkName(ctx, app); err != nil {
		return apps.App{}, err
	}
	return a.scenarios.SaveApp(app)
}

func (a *App) checkName(ctx context.Context, app apps.App) error {
	labels, err := a.containerLabels(ctx)
	if err != nil {
		return err
	}
	return apps.NameConflict(app.Name, app.ID, labels)
}

// AppCommand returns the docker build and docker run commands equivalent
// to running app, for Show the command.
func (a *App) AppCommand(app apps.App) (string, error) {
	if err := app.Normalize(); err != nil {
		return "", err
	}
	return apps.Command(app), nil
}

// CheckPorts says which host ports of the run form are taken: published
// by a running container other than app id's, or answering a short TCP
// dial on 127.0.0.1. It never listens.
func (a *App) CheckPorts(ctx context.Context, id string, ports []apps.Port) ([]apps.PortWarning, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	cs, err := a.docker.Containers(ctx)
	if err != nil {
		return nil, err
	}
	published := map[string]string{}
	for _, c := range cs {
		if c.State != "running" || (id != "" && c.Labels[apps.Label] == id) {
			continue
		}
		for _, p := range c.Ports {
			if p.PublicPort != 0 {
				published[strconv.Itoa(int(p.PublicPort))+"/"+p.Type] = c.Name
			}
		}
	}
	return apps.PortWarnings(ports, published, apps.Answers), nil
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
	if !slices.Contains([]string{scenarios.AppUp, scenarios.AppRebuild, scenarios.AppStart, scenarios.AppStop}, action) {
		return "", fmt.Errorf("unknown app action: %s", action)
	}
	app, err := a.scenarios.App(id)
	if err != nil {
		return "", err
	}
	if err := a.checkName(ctx, app); err != nil {
		return "", err
	}
	run := scenarios.AppRun{Action: action}
	if action == scenarios.AppUp || action == scenarios.AppRebuild {
		started := time.Now()
		run.After = func(context.Context, func(string)) error {
			// The build worked; a failed write only loses the stale hint.
			_ = a.scenarios.MarkBuilt(id, started)
			return nil
		}
	}
	r, err := a.runner.RunApp(app, run)
	return r.ID, err
}

// RemoveApp removes app id's containers and network as compose down does,
// with its image when removeImage is set, then exactly the volumes named,
// and forgets the app when forget is set. The frontend confirms first and
// passes what it showed. It returns the ID of the run, as RunApp does.
func (a *App) RemoveApp(id string, removeImage bool, volumeNames []string, forget bool) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if slices.Contains(volumeNames, "") {
		return "", errors.New("an empty volume name was passed")
	}
	app, err := a.scenarios.App(id)
	if err != nil {
		return "", err
	}
	run := scenarios.AppRun{Action: scenarios.AppRemove, RemoveImage: removeImage}
	run.After = func(ctx context.Context, line func(string)) error {
		var errs []error
		for _, v := range volumeNames {
			line("Removing volume " + v)
			if err := a.docker.RemoveVolume(ctx, v); err != nil {
				errs = append(errs, err)
			}
		}
		if forget {
			if err := a.scenarios.DeleteApp(id); err != nil && !errors.Is(err, apps.ErrNotFound) {
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
	r, err := a.runner.RunApp(app, run)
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
