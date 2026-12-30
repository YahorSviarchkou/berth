package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"sync"
	"time"

	dockerevents "github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/desktop"
	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/events"
	"github.com/YahorSviarchkou/berth/internal/logs"
	"github.com/YahorSviarchkou/berth/internal/notices"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
	"github.com/YahorSviarchkou/berth/internal/stats"
	"github.com/YahorSviarchkou/berth/internal/update"
)

// Event names; main.go registers their payload types.
const (
	eventDockerChanged  = "docker:changed"
	eventDockerState    = "docker:state"
	eventStatsList      = "stats:list"
	eventStatsContainer = "stats:container"
	eventLogsLines      = "logs:lines"
	eventProjectLogs    = "logs:project"
	eventStreamError    = "stream:error"
	eventStreamEnded    = "stream:ended"
	eventVisibility     = "app:visibility"
	eventUpdate         = "update:available"
	eventUpdateCheck    = "update:check"
	eventScenarioOutput = "scenario:output"
	eventScenarioDone   = "scenario:done"
	eventNotices        = "notices:changed"
	eventNoticeOpen     = "notices:open"
)

// Kinds of stream a StreamError names.
const (
	streamKindLogs  = "logs"
	streamKindStats = "stats"
)

const (
	eventsWindow      = 100 * time.Millisecond
	listStatsInterval = 5 * time.Second
	tooltipTimeout    = 10 * time.Second
	// updateDelay keeps the update check clear of startup.
	updateDelay = 5 * time.Second
)

// DockerState is the payload of the docker:state event: whether the /events
// stream is connected, and the error that broke it.
type DockerState struct {
	Connected bool   `json:"connected"`
	Error     string `json:"error"`
}

// LogBatch is the payload of the logs:lines event: new lines of the followed
// container. Gen is the generation FollowLogs returned for the stream that
// read them, so the frontend can drop batches of a stream it replaced.
type LogBatch struct {
	ContainerID string      `json:"containerId"`
	Gen         uint64      `json:"gen"`
	Lines       []logs.Line `json:"lines"`
}

// ProjectLogBatch is the payload of the logs:project event: containers and
// lines of the followed compose project. Gen is the generation
// FollowProjectLogs returned.
type ProjectLogBatch struct {
	Project string `json:"project"`
	Gen     uint64 `json:"gen"`
	logs.ProjectBatch
}

// StreamError is the payload of the stream:error event: a stream stopped on
// an error after its binding had returned. Kind is "logs" or "stats".
// "list-stats" is kept for the list refresh, which today skips containers
// that fail and never stops on an error, so it is not sent. Gen is the
// generation FollowLogs or FollowProjectLogs returned for a logs stream, 0
// for stats; ContainerID is empty for the logs of a project.
type StreamError struct {
	Kind        string `json:"kind"`
	ContainerID string `json:"containerId"`
	Gen         uint64 `json:"gen"`
	Error       string `json:"error"`
}

// StreamEnded is the payload of the stream:ended event: a logs stream
// reached the end of the log, which happens when the container stops. Kind
// is "logs"; Gen is the generation FollowLogs returned.
type StreamEnded struct {
	Kind        string `json:"kind"`
	ContainerID string `json:"containerId"`
	Gen         uint64 `json:"gen"`
}

// ImageView is an image as the Images screen shows it, with its source.
type ImageView struct {
	docker.Image
	Source compose.Source `json:"source"`
}

// App is the Wails service whose exported methods the frontend calls. Each
// binding validates its input and hands the work to a service. Bindings
// take the per-call context Wails cancels with the call; streams run on the
// application context from ServiceStartup.
type App struct {
	docker  *docker.Service
	stats   *stats.Service
	logs    *logs.Service
	events  events.Source
	desktop desktop.Desktop
	updates *update.Checker
	notices *notices.Service
	// compose and runner run scenarios; nil without Docker, like docker.
	compose   *compose.CLI
	runner    *scenarios.Runner
	scenarios *scenarios.Store
	// launcher does what the Projects screen asks; nil without Docker.
	launcher *scenarios.Launcher
	// folders places the items of the Projects screen; it needs no Docker.
	folders *scenarios.Folders
	// fileCheck finds the projects whose files are gone.
	fileCheck *scenarios.FileCheck
	// dockerErr is why the Docker client could not be created; the services
	// are nil then.
	dockerErr error
	// picker shows the file dialogs of Open…; main sets it with useWindow.
	picker picker
	// hasFocus asks the window for the focus; useWindow sets it.
	hasFocus func() bool

	streams *streams
	emit    func(name string, data any)
	tooltip func(text string)
	// refresh asks the tooltip loop to recount containers.
	refresh chan struct{}

	mu      sync.Mutex
	visible bool
	// running caches the IDs of running containers for the list stats
	// refresh; Containers and the tooltip loop update it.
	running []string
}

// NewApp builds the services over cli. A nil cli means Docker could not be
// set up: every Docker binding then returns dockerErr. Scenarios are kept
// in store either way. noticesPath is the file of the notification switch.
func NewApp(cli *client.Client, dockerErr error, d desktop.Desktop, store *scenarios.Store, noticesPath string) *App {
	// Without a home folder the folder view stops at the filesystem root.
	home, _ := os.UserHomeDir()
	a := &App{
		desktop:   d,
		updates:   update.New(version),
		dockerErr: dockerErr,
		scenarios: store,
		folders:   scenarios.NewFolders(home),
		fileCheck: scenarios.NewFileCheck(),
		streams:   newStreams(context.Background()),
		emit:      func(string, any) {},
		tooltip:   func(string) {},
		refresh:   make(chan struct{}, 1),
		visible:   true,
		hasFocus:  func() bool { return false },
	}
	var inspector notices.Inspector
	if cli != nil {
		inspector = cli
		a.docker = docker.NewService(cli)
		a.stats = stats.NewService(cli)
		a.logs = logs.NewService(cli)
		a.events = cli
		// The compose CLI reaches the Engine Berth shows, whatever its own
		// context says.
		a.compose = compose.NewCLI(cli.DaemonHost())
		a.runner = scenarios.NewRunner(a.compose,
			func(o scenarios.Output) { a.emit(eventScenarioOutput, o) },
			// First the end of the run, which carries its error, then what
			// the notice says about it.
			func(d scenarios.Done) {
				a.emit(eventScenarioDone, d)
				a.notices.RunEnded(d)
			},
		)
		a.runner.OnStart = func(run scenarios.Run) { a.notices.RunStarted(run) }
		a.launcher = scenarios.NewLauncher(store, a.runner, a.compose, a.docker)
	}
	a.notices = notices.New(inspector, d, noticesPath, a.focused,
		func(u notices.Update) { a.emit(eventNotices, u) })
	return a
}

// attach connects the App to the event bus and the tray tooltip. main calls
// it before the application runs.
func (a *App) attach(emit func(name string, data any), tooltip func(text string)) {
	a.emit = emit
	a.tooltip = tooltip
}

// ServiceStartup starts the Docker events hub, the notices, the tray
// tooltip loop and the startup update check on the application context;
// Wails cancels it on shutdown.
func (a *App) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	a.streams = newStreams(ctx)
	go a.tooltipLoop(ctx)
	a.refreshTooltip()
	go a.notices.Run(ctx)
	// Every start asks GitHub, so a release published since the last
	// check is found without waiting for the day to pass.
	go a.checkUpdate(ctx, true)
	if a.events != nil {
		hub := events.NewHub(a.events, eventsWindow, a.onChange, a.onState)
		hub.Invalidate = func(id string) {
			// docker update changes a CPU limit live.
			a.stats.ForgetLimits(id)
			if id == "" {
				a.notices.Missed()
			}
		}
		hub.Observe = func(m dockerevents.Message) {
			a.notices.Handle(m)
			a.logs.Observe(m)
		}
		go hub.Run(ctx)
	}
	return nil
}

// ServiceShutdown stops every stream and cancels running scenarios.
func (a *App) ServiceShutdown() error {
	a.streams.pause()
	if a.runner != nil {
		a.runner.Shutdown()
	}
	return nil
}

func (a *App) onChange(c events.Change) {
	a.emit(eventDockerChanged, c)
	if c.Containers || c.Resync {
		a.refreshTooltip()
	}
}

func (a *App) onState(connected bool, err error) {
	if !connected {
		a.notices.Missed()
	}
	state := DockerState{Connected: connected}
	if err != nil {
		state.Error = err.Error()
	}
	a.emit(eventDockerState, state)
	a.refreshTooltip()
}

// refreshTooltip asks the tooltip loop to recount; requests that arrive
// while one is pending merge into it.
func (a *App) refreshTooltip() {
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

// tooltipLoop recounts containers for the tray tooltip on request, one
// ContainerList at a time, so a burst of changes never queues requests.
func (a *App) tooltipLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.refresh:
		}
		a.tooltip(a.countTooltip(ctx))
	}
}

func (a *App) countTooltip(ctx context.Context) string {
	if a.docker == nil {
		return "Berth · Docker is not available"
	}
	ctx, cancel := context.WithTimeout(ctx, tooltipTimeout)
	defer cancel()
	cs, err := a.docker.Containers(ctx)
	if err != nil {
		return "Berth · Docker is not connected"
	}
	a.setRunning(cs)
	return trayTooltip(cs)
}

// setVisible stops every stream but the events hub when the window hides
// or minimises, and asks the frontend to reload when it comes back. Showing
// the window also runs the update check again, which asks GitHub only when
// a day has passed, so Berth kept in the tray for days still learns of a
// release without a timer. Repeated calls with the same value do nothing,
// so every platform signal for the same change can call it.
func (a *App) setVisible(visible bool) {
	a.mu.Lock()
	if a.visible == visible {
		a.mu.Unlock()
		return
	}
	a.visible = visible
	a.mu.Unlock()

	if !visible {
		a.streams.pause()
		a.emit(eventVisibility, false)
		return
	}
	a.streams.resume()
	go a.checkUpdate(a.streams.parent, false)
	a.emit(eventVisibility, true)
	a.emit(eventDockerChanged, events.Change{Containers: true, Images: true, Volumes: true, Resync: true})
}

func (a *App) setRunning(cs []docker.Container) {
	ids := runningIDs(cs)
	a.mu.Lock()
	a.running = ids
	a.mu.Unlock()
}

func (a *App) runningIDs() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.running)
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

func requireProject(name string) error {
	if name == "" {
		return errors.New("no project selected")
	}
	return nil
}

// Version returns the Berth version this binary was built as, "dev"
// outside release builds.
func (a *App) Version() string {
	return version
}

// checkUpdate runs the update check after updateDelay and pushes a release
// it has not pushed before; force asks GitHub even within the day.
// update.Checker runs one check at a time.
func (a *App) checkUpdate(ctx context.Context, force bool) {
	a.updates.Run(ctx, updateDelay, force, func(n update.Notice) { a.emit(eventUpdate, n) })
}

// UpdateNotice returns the newer release the update check found, or nil
// before the check or when Berth is up to date.
func (a *App) UpdateNotice() *update.Notice {
	return a.updates.Notice()
}

// DismissUpdate hides the startup toast for version on later starts; the
// footer chip stays while the update exists.
func (a *App) DismissUpdate(version string) error {
	return a.updates.Dismiss(version)
}

// UpdateStatus returns what the version popover shows before a check: the
// running version, the last check, a known newer release and why checks
// are off, if they are. It makes no request.
func (a *App) UpdateStatus() update.Status {
	return a.updates.Status()
}

// CheckForUpdates asks GitHub now, whatever the time since the last check,
// and returns the popover's new status. A check already in progress is
// joined, not repeated.
func (a *App) CheckForUpdates(ctx context.Context) (update.Status, error) {
	return a.updates.CheckNow(ctx)
}

// requestUpdateCheck asks the frontend to open the version popover and
// check, for the tray's Check for updates….
func (a *App) requestUpdateCheck() {
	a.emit(eventUpdateCheck, nil)
}

// focused reports whether the user is looking at Berth: the window is shown
// and has the focus.
func (a *App) focused() bool {
	a.mu.Lock()
	visible := a.visible
	a.mu.Unlock()
	return visible && a.hasFocus()
}

// openNotice asks the frontend to open what the desktop notification id was
// about, unless its entry is gone.
func (a *App) openNotice(id string) {
	if entry := a.notices.Subject(id); entry != "" {
		a.emit(eventNoticeOpen, entry)
	}
}

// Notices returns the entries of the Notifications panel and its switch.
// Changes arrive as notices:changed events.
func (a *App) Notices() notices.State {
	return a.notices.State()
}

// NoticesSeen says that the user opened the panel, which clears the badge
// and the dot of the bell.
func (a *App) NoticesSeen() notices.State {
	return a.notices.Seen()
}

// ClearNotices removes every entry of the panel.
func (a *App) ClearNotices() notices.State {
	return a.notices.Clear()
}

// SetDesktopNotices turns desktop notifications on or off and remembers it.
// An error means that only the remembering failed.
func (a *App) SetDesktopNotices(on bool) error {
	return a.notices.SetDesktop(on)
}

// Engine returns the version and platform of the connected Docker Engine.
func (a *App) Engine(ctx context.Context) (docker.Engine, error) {
	if err := a.ready(); err != nil {
		return docker.Engine{}, err
	}
	return a.docker.Engine(ctx)
}

// Containers returns all containers grouped by compose project.
func (a *App) Containers(ctx context.Context) ([]compose.Group, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	cs, err := a.docker.Containers(ctx)
	if err != nil {
		return nil, err
	}
	a.setRunning(cs)
	return compose.GroupContainers(cs), nil
}

// Container returns the details of one container.
func (a *App) Container(ctx context.Context, id string) (docker.ContainerDetail, error) {
	if err := a.ready(); err != nil {
		return docker.ContainerDetail{}, err
	}
	if err := requireID(id); err != nil {
		return docker.ContainerDetail{}, err
	}
	return a.docker.Container(ctx, id)
}

// StartContainer starts one container.
func (a *App) StartContainer(ctx context.Context, id string) error {
	return a.each(ctx, []string{id}, a.docker.Start)
}

// StopContainer stops one container.
func (a *App) StopContainer(ctx context.Context, id string) error {
	return a.each(ctx, []string{id}, a.docker.Stop)
}

// RestartContainer restarts one container.
func (a *App) RestartContainer(ctx context.Context, id string) error {
	return a.each(ctx, []string{id}, a.docker.Restart)
}

// RemoveContainer removes one container; force also removes it while it
// runs. The frontend confirms first.
func (a *App) RemoveContainer(ctx context.Context, id string, force bool) error {
	return a.each(ctx, []string{id}, func(ctx context.Context, id string) error {
		return a.docker.Remove(ctx, id, force)
	})
}

// StartContainers starts the given containers, for example a compose
// project.
func (a *App) StartContainers(ctx context.Context, ids []string) error {
	return a.each(ctx, ids, a.docker.Start)
}

// StopContainers stops the given containers, for example a compose project.
func (a *App) StopContainers(ctx context.Context, ids []string) error {
	return a.each(ctx, ids, a.docker.Stop)
}

// RestartContainers restarts the given containers.
func (a *App) RestartContainers(ctx context.Context, ids []string) error {
	return a.each(ctx, ids, a.docker.Restart)
}

// RemoveContainers removes the given stopped containers. The frontend
// confirms first.
func (a *App) RemoveContainers(ctx context.Context, ids []string) error {
	return a.each(ctx, ids, func(ctx context.Context, id string) error {
		return a.docker.Remove(ctx, id, false)
	})
}

// each runs action for every id and joins the errors, so one failing
// container does not stop the others.
func (a *App) each(ctx context.Context, ids []string, action func(ctx context.Context, id string) error) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return errors.New("no containers selected")
	}
	for _, id := range ids {
		if err := requireID(id); err != nil {
			return err
		}
	}
	defer a.notices.Acting(ids...)()
	var errs []error
	for _, id := range ids {
		if err := action(ctx, id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Images returns all images with their sources.
func (a *App) Images(ctx context.Context) ([]ImageView, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	imgs, cs, err := a.docker.Images(ctx)
	if err != nil {
		return nil, err
	}
	sources := compose.ImageSources(imgs, cs)
	views := make([]ImageView, len(imgs))
	for i, img := range imgs {
		views[i] = ImageView{Image: img, Source: sources[i]}
	}
	return views, nil
}

// RemoveImages removes the given images. The frontend confirms first. An
// image whose tags changed since then stays, and so does one that fails;
// the others still go.
func (a *App) RemoveImages(ctx context.Context, images []docker.ImageSelection) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(images) == 0 {
		return errors.New("no images selected")
	}
	var errs []error
	for _, img := range images {
		if err := a.docker.RemoveImage(ctx, img.ID, img.Tags); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Volumes returns all volumes without their sizes; VolumeSizes measures
// them.
func (a *App) Volumes(ctx context.Context) ([]docker.Volume, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.docker.Volumes(ctx)
}

// VolumeSizes returns the size of each volume by name, -1 when unknown. It
// is slow, so only the Volumes screen calls it.
func (a *App) VolumeSizes(ctx context.Context) (map[string]int64, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.docker.VolumeSizes(ctx)
}

// BuildCache measures the build cache. The Images screen calls it apart from
// the list, which must not wait for it.
func (a *App) BuildCache(ctx context.Context) (docker.BuildCache, error) {
	if err := a.ready(); err != nil {
		return docker.BuildCache{}, err
	}
	return a.docker.BuildCache(ctx)
}

// CleanBuildCache removes the unused build cache and returns the bytes
// freed. The frontend confirms first.
func (a *App) CleanBuildCache(ctx context.Context) (int64, error) {
	if err := a.ready(); err != nil {
		return 0, err
	}
	return a.docker.CleanBuildCache(ctx)
}

// RemoveVolumes removes the given volumes. The frontend confirms first.
func (a *App) RemoveVolumes(ctx context.Context, names []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("no volumes selected")
	}
	var errs []error
	for _, name := range names {
		if err := a.docker.RemoveVolume(ctx, name); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ProjectResources returns the containers, networks and candidate volumes
// of a compose project, for the confirmation before RemoveProject.
func (a *App) ProjectResources(ctx context.Context, project string) (docker.ProjectResources, error) {
	if err := a.ready(); err != nil {
		return docker.ProjectResources{}, err
	}
	return a.docker.ProjectResources(ctx, project)
}

// RemoveProject removes exactly the given containers, networks and volumes
// of a compose project, as docker compose down does. The frontend confirms
// first and passes what it showed.
func (a *App) RemoveProject(ctx context.Context, containerIDs, networkIDs, volumeNames []string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if len(containerIDs)+len(networkIDs)+len(volumeNames) == 0 {
		return errors.New("nothing selected to remove")
	}
	for _, list := range [][]string{containerIDs, networkIDs, volumeNames} {
		if slices.Contains(list, "") {
			return errors.New("an empty name or ID was passed")
		}
	}
	defer a.notices.Acting(containerIDs...)()
	return a.docker.RemoveProject(ctx, containerIDs, networkIDs, volumeNames)
}

// WatchListStats turns the stats refresh of the containers list on while the
// Containers screen is visible, and off when it goes away. It stays off
// while the window is hidden.
func (a *App) WatchListStats(on bool) {
	if !on || a.stats == nil {
		a.streams.stop(streamListStats)
		return
	}
	a.streams.start(streamListStats, "", func(ctx context.Context, _ uint64) {
		a.stats.Poll(ctx, listStatsInterval, a.runningIDs, func(samples []stats.Sample) {
			if ctx.Err() == nil {
				a.emit(eventStatsList, samples)
			}
		})
	})
}

// OpenContainer starts the stats stream of the container shown on the
// details screen, replacing the previous one.
func (a *App) OpenContainer(id string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if err := requireID(id); err != nil {
		return err
	}
	// While the window is hidden start refuses; the frontend opens the
	// stream again when the window is shown.
	a.streams.start(streamContainerStats, id, func(ctx context.Context, _ uint64) {
		err := a.stats.Stream(ctx, id, func(s stats.Sample) {
			if ctx.Err() == nil {
				a.emit(eventStatsContainer, s)
			}
		})
		a.streamEnded(ctx, streamKindStats, id, 0, err)
	})
	return nil
}

// CloseContainer stops the stats stream of container id. A stream that
// already follows another container stays: the details screen of the next
// container may have opened it before this call arrived.
func (a *App) CloseContainer(id string) {
	a.streams.stopID(streamContainerStats, id)
}

// FollowLogs streams the last tail lines of a container and then new ones as
// logs:lines events, replacing the previous stream. It returns the
// generation of the new stream, which every batch it sends carries; the
// generations of one run only increase. It returns 0 and starts nothing
// while the window is hidden.
func (a *App) FollowLogs(id string, tail int) (uint64, error) {
	if err := a.ready(); err != nil {
		return 0, err
	}
	if err := requireID(id); err != nil {
		return 0, err
	}
	gen, _ := a.streams.start(streamLogs, id, func(ctx context.Context, gen uint64) {
		err := a.logs.Follow(ctx, id, tail, func(lines []logs.Line) {
			if ctx.Err() == nil {
				a.emit(eventLogsLines, LogBatch{ContainerID: id, Gen: gen, Lines: lines})
			}
		})
		a.streamEnded(ctx, streamKindLogs, id, gen, err)
	})
	return gen, nil
}

// FollowProjectLogs streams the last tail lines of every container of a
// compose project, merged by time, and then new ones as logs:project
// events. It replaces the previous log stream, of a container or a project,
// and returns the generation of the new one, as FollowLogs does; StopLogs
// stops it. Containers that come, go or start again are picked up from the
// Docker events.
func (a *App) FollowProjectLogs(project string, tail int) (uint64, error) {
	if err := a.ready(); err != nil {
		return 0, err
	}
	if err := requireProject(project); err != nil {
		return 0, err
	}
	gen, _ := a.streams.start(streamLogs, "", func(ctx context.Context, gen uint64) {
		err := a.logs.FollowProject(ctx, project, tail, a.docker.Containers, func(b logs.ProjectBatch) {
			if ctx.Err() == nil {
				a.emit(eventProjectLogs, ProjectLogBatch{Project: project, Gen: gen, ProjectBatch: b})
			}
		})
		// It ends by itself only on an error.
		if err != nil {
			a.streamEnded(ctx, streamKindLogs, "", gen, err)
		}
	})
	return gen, nil
}

// StopLogs stops the log stream of generation gen. A newer stream stays:
// the stop may arrive after the start that replaced gen.
func (a *App) StopLogs(gen uint64) {
	a.streams.stopGen(streamLogs, gen)
}

// streamEnded reports why a stream of generation gen ended, unless it was
// stopped on purpose: an error as a stream:error event, and the clean end
// of a log as a stream:ended event, so the frontend can follow the
// container again once it runs.
func (a *App) streamEnded(ctx context.Context, kind, id string, gen uint64, err error) {
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		if kind == streamKindLogs {
			a.emit(eventStreamEnded, StreamEnded{Kind: kind, ContainerID: id, Gen: gen})
		}
		return
	}
	log.Printf("%s stream of %s: %v", kind, id, err)
	a.emit(eventStreamError, StreamError{Kind: kind, ContainerID: id, Gen: gen, Error: err.Error()})
}

// ExportLogs writes the whole log of a container to a .log file in the
// Downloads folder and returns its path.
func (a *App) ExportLogs(ctx context.Context, id string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if err := requireID(id); err != nil {
		return "", err
	}
	c, err := a.docker.Container(ctx, id)
	if err != nil {
		return "", err
	}
	dir, err := a.desktop.DownloadsDir()
	if err != nil {
		return "", err
	}
	path, err := exportLogFile(dir, exportFileName(c.Name, id, time.Now()), func(w io.Writer) error {
		return a.logs.Export(ctx, id, w)
	})
	if err == nil {
		a.notices.Exported(c.Name, path)
	}
	return path, err
}

// ExportProjectLogs writes the whole logs of the given containers of a
// compose project, merged by time, to one .log file in the Downloads folder
// and returns its path.
func (a *App) ExportProjectLogs(ctx context.Context, project string, ids []string) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	if err := requireProject(project); err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", errors.New("no service is chosen")
	}
	cs, err := a.docker.Containers(ctx)
	if err != nil {
		return "", err
	}
	sources, err := logs.ProjectSources(cs, project, ids)
	if err != nil {
		return "", err
	}
	dir, err := a.desktop.DownloadsDir()
	if err != nil {
		return "", err
	}
	path, err := exportLogFile(dir, exportFileName(project, "", time.Now()), func(w io.Writer) error {
		// The merged log is written line by line.
		buf := bufio.NewWriterSize(w, 64<<10)
		if err := a.logs.ExportProject(ctx, sources, buf); err != nil {
			return err
		}
		return buf.Flush()
	})
	if err == nil {
		a.notices.Exported(project, path)
	}
	return path, err
}

// OpenFolder opens a host folder, such as a bind mount source or a compose
// project folder, in the file manager.
func (a *App) OpenFolder(path string) error {
	if path == "" {
		return errors.New("no folder to open")
	}
	return a.desktop.OpenFolder(path)
}

// ShowFile shows a host file, such as an exported log, in its folder in the
// file manager.
func (a *App) ShowFile(path string) error {
	if path == "" {
		return errors.New("no file to show")
	}
	return a.desktop.ShowFile(path)
}

// OpenTerminal opens a terminal with a shell inside a running container.
func (a *App) OpenTerminal(ctx context.Context, id string, shell string) error {
	if err := a.ready(); err != nil {
		return err
	}
	if err := requireID(id); err != nil {
		return err
	}
	if err := checkShell(shell); err != nil {
		return err
	}
	c, err := a.docker.Container(ctx, id)
	if err != nil {
		return err
	}
	return a.desktop.OpenTerminal(execCommand(a.docker.Host(), c.ID, shell))
}

// Scenarios returns every saved scenario, by project and name.
func (a *App) Scenarios() ([]scenarios.Scenario, error) {
	list, err := a.scenarios.List()
	if list == nil {
		list = []scenarios.Scenario{}
	}
	return list, err
}

// SaveScenario adds a scenario when its ID is empty, or replaces the one
// with its ID, and returns it as stored.
func (a *App) SaveScenario(sc scenarios.Scenario) (scenarios.Scenario, error) {
	return a.scenarios.Save(sc)
}

// DeleteScenario deletes a saved scenario; its containers stay as they
// are. The frontend confirms first.
func (a *App) DeleteScenario(id string) error {
	if id == "" {
		return errors.New("no scenario selected")
	}
	return a.scenarios.Delete(id)
}

// DeleteScenarios deletes the scenarios ids of project, exactly those the
// confirmation listed; containers stay as they are. It refuses while a run
// of the project is going.
func (a *App) DeleteScenarios(project string, ids []string) error {
	if project == "" || len(ids) == 0 || slices.Contains(ids, "") {
		return errors.New("no scenarios selected")
	}
	if a.launcher == nil {
		// Without Docker no run can be going.
		return a.scenarios.DeleteScenarios(project, ids)
	}
	return a.launcher.DeleteScenarios(project, ids)
}

// ProjectServices returns every service of a compose project, those behind
// profiles too, with what each depends on, for the scenario editor. It runs
// docker compose config.
func (a *App) ProjectServices(ctx context.Context, project compose.Project) ([]compose.Service, error) {
	if err := a.ready(); err != nil {
		return nil, err
	}
	return a.compose.Services(ctx, project)
}

// ProjectGraph returns the dependency graph of a compose project, laid out
// in start order, for the Dependencies view. It runs docker compose config;
// when that fails, as when the compose files have moved, it reads the
// depends_on labels of the project's containers instead and says why in
// Reason. The view joins container state itself from the live list.
func (a *App) ProjectGraph(ctx context.Context, project compose.Project) (compose.Graph, error) {
	if err := a.ready(); err != nil {
		return compose.Graph{}, err
	}
	return compose.ProjectGraph(ctx, a.compose, a.docker, project)
}

// RunScenario brings up the services of scenario id and returns the ID of
// the run, whose output arrives as scenario:output events and whose end as
// a scenario:done event. A project runs one scenario at a time.
func (a *App) RunScenario(id string) (string, error) {
	sc, err := a.runnable(id)
	if err != nil {
		return "", err
	}
	run, err := a.runner.Up(sc)
	return run.ID, err
}

// StopScenario stops the services of scenario id, not the ones they depend
// on, and returns the ID of the run, as RunScenario does.
func (a *App) StopScenario(id string) (string, error) {
	sc, err := a.runnable(id)
	if err != nil {
		return "", err
	}
	run, err := a.runner.Stop(sc)
	return run.ID, err
}

// UpAll brings up a compose project with a plain `docker compose up -d`:
// compose picks the services, so COMPOSE_PROFILES applies; nothing is
// stopped. It returns the ID of the run, as RunScenario does, and shares its one run
// per project.
func (a *App) UpAll(project compose.Project) (string, error) {
	if err := a.ready(); err != nil {
		return "", err
	}
	run, err := a.runner.UpAll(project)
	return run.ID, err
}

// runnable returns scenario id when Docker is there to run it.
func (a *App) runnable(id string) (scenarios.Scenario, error) {
	if err := a.ready(); err != nil {
		return scenarios.Scenario{}, err
	}
	if id == "" {
		return scenarios.Scenario{}, errors.New("no scenario selected")
	}
	return a.scenarios.Get(id)
}

// ScenarioRuns returns the scenario runs that are going, oldest first; a
// window that was reloaded picks up the runs it started before.
func (a *App) ScenarioRuns() []scenarios.Run {
	if a.runner == nil {
		return []scenarios.Run{}
	}
	return a.runner.Runs()
}

// CancelScenarioRun cancels a running scenario; compose stops where it is,
// and what it already started keeps running.
func (a *App) CancelScenarioRun(runID string) {
	if a.runner != nil {
		a.runner.Cancel(runID)
	}
}
