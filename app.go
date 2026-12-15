package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/client"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/desktop"
	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/logs"
	"github.com/YahorSviarchkou/berth/internal/stats"
)

var errNotImplemented = errors.New("not implemented")

// DockerState is the payload of the docker:state event: whether the /events
// stream is connected, and the error that broke it.
type DockerState struct {
	Connected bool   `json:"connected"`
	Error     string `json:"error"`
}

// LogBatch is the payload of the logs:lines event: new lines of the followed
// container.
type LogBatch struct {
	ContainerID string      `json:"containerId"`
	Lines       []logs.Line `json:"lines"`
}

// ImageView is an image as the Images screen shows it, with its source.
type ImageView struct {
	docker.Image
	Source compose.Source `json:"source"`
}

// App is the Wails service whose exported methods the frontend calls. Each
// binding validates its input and hands the work to a service.
type App struct {
	// ctx lives as long as the application; see ServiceStartup.
	ctx     context.Context
	docker  *docker.Service
	stats   *stats.Service
	logs    *logs.Service
	desktop desktop.Desktop
	// dockerErr is why the Docker client could not be created; the services
	// are nil then.
	dockerErr error
}

// NewApp builds the services over cli. A nil cli means Docker could not be
// set up: every Docker binding then returns dockerErr.
func NewApp(cli *client.Client, dockerErr error, d desktop.Desktop) *App {
	a := &App{ctx: context.Background(), desktop: d, dockerErr: dockerErr}
	if cli != nil {
		a.docker = docker.NewService(cli)
		a.stats = stats.NewService(cli)
		a.logs = logs.NewService(cli)
	}
	return a
}

// ServiceStartup keeps the application context for the bindings; Wails
// cancels it on shutdown.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.ctx = ctx
	return nil
}

func (a *App) ready() error {
	if a.docker == nil {
		return fmt.Errorf("docker is not available: %w", a.dockerErr)
	}
	return nil
}

func requireID(id string) error {
	if id == "" {
		return errors.New("no container selected")
	}
	return nil
}

// Engine returns the version and platform of the connected Docker Engine.
func (a *App) Engine() (docker.Engine, error) {
	if err := a.ready(); err != nil {
		return docker.Engine{}, err
	}
	return a.docker.Engine(a.ctx)
}

// Containers returns all containers grouped by compose project.
func (a *App) Containers() ([]compose.Group, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	cs, err := a.docker.Containers(a.ctx)
	if err != nil {
		return nil, err
	}
	return compose.GroupContainers(cs), nil
}

// Container returns the details of one container.
func (a *App) Container(id string) (docker.ContainerDetail, error) {
	if err := a.ready(); err != nil {
		return docker.ContainerDetail{}, err
	}
	if err := requireID(id); err != nil {
		return docker.ContainerDetail{}, err
	}
	return a.docker.Container(a.ctx, id)
}

// StartContainer starts one container.
func (a *App) StartContainer(id string) error {
	return a.each([]string{id}, a.docker.Start)
}

// StopContainer stops one container.
func (a *App) StopContainer(id string) error {
	return a.each([]string{id}, a.docker.Stop)
}

// RestartContainer restarts one container.
func (a *App) RestartContainer(id string) error {
	return a.each([]string{id}, a.docker.Restart)
}

// RemoveContainer removes one container; force also removes it while it
// runs. The frontend confirms first.
func (a *App) RemoveContainer(id string, force bool) error {
	return a.each([]string{id}, func(ctx context.Context, id string) error {
		return a.docker.Remove(ctx, id, force)
	})
}

// StopContainers stops the given containers, for example a compose project.
func (a *App) StopContainers(ids []string) error {
	return a.each(ids, a.docker.Stop)
}

// RestartContainers restarts the given containers.
func (a *App) RestartContainers(ids []string) error {
	return a.each(ids, a.docker.Restart)
}

// RemoveContainers removes the given stopped containers. The frontend
// confirms first.
func (a *App) RemoveContainers(ids []string) error {
	return a.each(ids, func(ctx context.Context, id string) error {
		return a.docker.Remove(ctx, id, false)
	})
}

// each runs action for every id and joins the errors, so one failing
// container does not stop the others.
func (a *App) each(ids []string, action func(ctx context.Context, id string) error) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("no containers selected")
	}
	var errs []error
	for _, id := range ids {
		if err := requireID(id); err != nil {
			return err
		}
		if err := action(a.ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Images returns all images with their sources.
func (a *App) Images() ([]ImageView, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	imgs, err := a.docker.Images(a.ctx)
	if err != nil {
		return nil, err
	}
	cs, err := a.docker.Containers(a.ctx)
	if err != nil {
		return nil, err
	}
	projects := make(map[string]compose.Project)
	for _, c := range cs {
		if p, ok := compose.ProjectFromLabels(c.Labels); ok {
			projects[p.Name] = p
		}
	}
	views := make([]ImageView, len(imgs))
	for i, img := range imgs {
		views[i] = ImageView{Image: img, Source: compose.ImageSource(img, projects)}
	}
	return views, nil
}

// RemoveImages removes the given images. The frontend confirms first.
func (a *App) RemoveImages(ids []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("no images selected")
	}
	var errs []error
	for _, id := range ids {
		if err := a.docker.RemoveImage(a.ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Volumes returns all volumes with their sizes.
func (a *App) Volumes() ([]docker.Volume, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.docker.Volumes(a.ctx)
}

// RemoveVolumes removes the given volumes. The frontend confirms first.
func (a *App) RemoveVolumes(names []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("no volumes selected")
	}
	var errs []error
	for _, name := range names {
		if err := a.docker.RemoveVolume(a.ctx, name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// WatchListStats turns the stats refresh of the containers list on while the
// Containers screen is visible, and off when it goes away.
func (a *App) WatchListStats(on bool) {
}

// OpenContainer starts the stats stream of the container shown on the
// details screen, replacing the previous one.
func (a *App) OpenContainer(id string) error {
	return errNotImplemented
}

// CloseContainer stops the streams of the details screen.
func (a *App) CloseContainer() {
}

// FollowLogs streams the last tail lines of a container and then new ones as
// logs:lines events, replacing the previous stream.
func (a *App) FollowLogs(id string, tail int) error {
	return errNotImplemented
}

// StopLogs stops the log stream.
func (a *App) StopLogs() {
}

// ExportLogs writes the whole log of a container to a .log file in the
// Downloads folder and returns its path.
func (a *App) ExportLogs(id string) (string, error) {
	return "", errNotImplemented
}

// OpenFolder opens a host folder, such as a bind mount source or a compose
// project folder, in the file manager.
func (a *App) OpenFolder(path string) error {
	if path == "" {
		return errors.New("no folder to open")
	}
	return a.desktop.OpenFolder(path)
}

// OpenTerminal opens a terminal with a shell inside a running container.
func (a *App) OpenTerminal(id string, shell string) error {
	if err := requireID(id); err != nil {
		return err
	}
	if shell == "" {
		return errors.New("no shell selected")
	}
	return a.desktop.OpenTerminal([]string{"docker", "exec", "-it", id, shell})
}
