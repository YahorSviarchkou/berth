package scenarios

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/YahorSviarchkou/berth/internal/apps"
	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/docker"
)

// Docker is what the Launcher needs of the Docker API.
type Docker interface {
	Containers(ctx context.Context) ([]docker.Container, error)
	ProjectResources(ctx context.Context, project string) (docker.ProjectResources, error)
	RemoveProject(ctx context.Context, containerIDs, networkIDs, volumeNames []string) error
	LabelledImage(ctx context.Context, ref, key, value string) (string, error)
	RemoveImageRef(ctx context.Context, ref, id string) error
	Start(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
}

var _ Docker = (*docker.Service)(nil)

// Files is what the Launcher needs of the compose CLI besides runs: reading
// a compose file for Open…, and checking an app's spec before a build.
type Files interface {
	ProjectFromFile(ctx context.Context, file string) (compose.Project, error)
	CheckSpec(ctx context.Context, p compose.Project, spec []byte) error
}

var _ Files = (*compose.CLI)(nil)

// Launcher is what the Projects screen does: opening compose files and
// Dockerfiles, and saving, running and removing Dockerfile apps. It keeps
// what it learns in the Store and runs through the Runner.
type Launcher struct {
	store  *Store
	runner *Runner
	files  Files
	docker Docker
	// answers dials a host port for the port check; a field so tests need
	// no network.
	answers func(ctx context.Context, port int) bool
	folders *Folders
}

// NewLauncher returns a Launcher over the store, the runner, the compose CLI
// and the Docker API.
func NewLauncher(store *Store, runner *Runner, files Files, d Docker) *Launcher {
	// Without a home folder the folder view stops at the filesystem root.
	home, _ := os.UserHomeDir()
	return &Launcher{store: store, runner: runner, files: files, docker: d, answers: apps.Answers, folders: NewFolders(home)}
}

// Folders places the folders of the Projects screen's items under their
// repositories, for its folder view.
func (l *Launcher) Folders(dirs []string) []Placement {
	return l.folders.Place(dirs)
}

// DeleteScenarios deletes the scenarios ids of project, exactly those the
// confirmation listed, unless a run of the project is going. Containers
// are not touched.
func (l *Launcher) DeleteScenarios(project string, ids []string) error {
	if l.runner.Busy(project) {
		return fmt.Errorf("a run of %s is going: wait for it to end, then delete", project)
	}
	return l.store.DeleteScenarios(project, ids)
}

// Kinds of file Open… tells apart.
const (
	KindCompose    = "compose"
	KindDockerfile = "dockerfile"
)

// Opened is what Open… found in a file. Kind is empty when the dialog was
// cancelled.
type Opened struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	// Project is the compose project of a compose file, not kept yet: the
	// Projects screen keeps it with Store.KeepProject, and the scenario
	// editor only with the scenario saved for it.
	Project compose.Project `json:"project"`
	// App is a new Dockerfile app with the run form's defaults, not saved
	// yet; Info is what the form shows about its Dockerfile.
	App  apps.App  `json:"app"`
	Info apps.Info `json:"info"`
}

// OpenPath tells a compose file from a Dockerfile. A compose file gives its
// project, a Dockerfile a new app with the run form's defaults, saved only
// when the form is; neither is stored here. composeOnly refuses a
// Dockerfile, for the scenario editor.
func (l *Launcher) OpenPath(ctx context.Context, path string, composeOnly bool) (Opened, error) {
	if !filepath.IsAbs(path) {
		return Opened{}, fmt.Errorf("%s is not an absolute path", path)
	}
	path = filepath.Clean(path)
	data, err := apps.ReadFile(path)
	if err != nil {
		return Opened{}, err
	}
	dockerfile := func() (Opened, error) {
		if composeOnly {
			return Opened{}, fmt.Errorf("%s is a Dockerfile: open it on the Projects screen to run it", filepath.Base(path))
		}
		return l.openDockerfile(ctx, path)
	}
	if apps.IsDockerfileName(filepath.Base(path)) {
		return dockerfile()
	}
	p, cerr := l.files.ProjectFromFile(ctx, path)
	if cerr == nil {
		if err := p.Validate(); err != nil {
			return Opened{}, err
		}
		if p.ConfigFiles == nil {
			p.ConfigFiles = []string{}
		}
		l.store.mu.Lock()
		defer l.store.mu.Unlock()
		if err := l.store.load(); err != nil {
			return Opened{}, err
		}
		if l.store.appNamed(p.Name) {
			return Opened{}, fmt.Errorf("a Dockerfile app is named %s: rename or remove it first", p.Name)
		}
		return Opened{Kind: KindCompose, Path: path, Project: p}, nil
	}
	if errors.Is(cerr, compose.ErrNoCLI) || ctx.Err() != nil {
		return Opened{}, cerr
	}
	if apps.LooksLikeDockerfile(data) {
		return dockerfile()
	}
	return Opened{}, fmt.Errorf("%s is neither a compose file nor a Dockerfile: %w", filepath.Base(path), cerr)
}

func (l *Launcher) openDockerfile(ctx context.Context, path string) (Opened, error) {
	info, err := apps.Inspect(path)
	if err != nil {
		return Opened{}, err
	}
	taken, err := l.takenNames(ctx)
	if err != nil {
		return Opened{}, err
	}
	draft := apps.Draft(path, info, func(name string) bool { return taken[name] })
	return Opened{Kind: KindDockerfile, Path: path, App: draft, Info: info}, nil
}

// takenNames are the project names a new app must not take: compose
// projects on Docker, projects of scenarios, opened ones and apps.
func (l *Launcher) takenNames(ctx context.Context) (map[string]bool, error) {
	names := map[string]bool{}
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range cs {
		if p := docker.ContainerProject(c.Labels); p != "" {
			names[p] = true
		}
	}
	l.store.mu.Lock()
	defer l.store.mu.Unlock()
	if err := l.store.load(); err != nil {
		return nil, err
	}
	for _, sc := range l.store.data.Scenarios {
		names[sc.Project.Name] = true
	}
	for _, p := range l.store.data.Opened {
		names[p.Name] = true
	}
	for _, a := range l.store.data.Apps {
		names[a.Name] = true
	}
	return names, nil
}

// AppView is an app as the Projects screen shows it.
type AppView struct {
	apps.App
	// Image is the image Berth builds for it.
	Image string `json:"image"`
	// Stale says the Dockerfile or the build settings changed after the
	// last successful build.
	Stale bool `json:"stale"`
}

// AppViews returns the Dockerfile apps of s by name, each with its image
// and whether its last build is out of date (apps.Stale). It needs no
// Docker, so the Projects screen lists the apps while Docker is down.
func AppViews(s *Store) ([]AppView, error) {
	list, err := s.Apps()
	if err != nil {
		return nil, err
	}
	out := make([]AppView, len(list))
	for i, a := range list {
		// A missing Dockerfile shows when the app is built.
		stale, _ := apps.Stale(a)
		out[i] = AppView{App: a, Image: a.Image(), Stale: stale}
	}
	return out, nil
}

// ErrRenameWithContainers refuses to rename an app that has containers:
// they would stay behind under the old project name.
var ErrRenameWithContainers = errors.New("remove the app's containers to rename it")

// SaveApp adds a Dockerfile app when its ID is empty, or replaces the one
// with its ID, and returns it as stored. It refuses any change while a run
// of the app is going (the run uses the settings it started with), a name
// a compose project on Docker already has, a rename while the old name
// still has containers, networks, named volumes or the image, and an .env
// file compose cannot read.
func (l *Launcher) SaveApp(ctx context.Context, a apps.App) (apps.App, error) {
	if err := a.Normalize(); err != nil {
		return apps.App{}, err
	}
	var old apps.App
	if a.ID != "" {
		var err error
		if old, err = l.store.App(a.ID); err != nil {
			return apps.App{}, err
		}
		if l.runner.AppBusy(a.ID) {
			return apps.App{}, fmt.Errorf("a run of %s is going: wait for it to end, then save", old.Name)
		}
	}
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return apps.App{}, err
	}
	if err := apps.NameConflict(a.Name, a.ID, labelsOf(cs)); err != nil {
		return apps.App{}, err
	}
	if a.ID != "" && old.Name != a.Name {
		if len(appContainers(cs, old)) > 0 {
			return apps.App{}, ErrRenameWithContainers
		}
		if err := l.renameLeftovers(ctx, old); err != nil {
			return apps.App{}, err
		}
	}
	if err := l.checkEnvFile(ctx, a); err != nil {
		return apps.App{}, err
	}
	return l.store.SaveApp(a)
}

// renameLeftovers refuses to rename app a while its old project still has
// networks, named volumes or the image: under the new name nothing would
// find them again.
func (l *Launcher) renameLeftovers(ctx context.Context, a apps.App) error {
	res, err := l.docker.ProjectResources(ctx, a.Name)
	if err != nil {
		return err
	}
	var left []string
	for _, n := range res.Networks {
		left = append(left, "network "+n.Name)
	}
	for _, v := range res.Volumes {
		if !v.Anonymous {
			left = append(left, "volume "+v.Name)
		}
	}
	id, err := l.docker.LabelledImage(ctx, a.Image(), apps.Label, a.ID)
	if err != nil {
		return err
	}
	if id != "" {
		left = append(left, "image "+a.Image())
	}
	if len(left) == 0 {
		return nil
	}
	return fmt.Errorf("%s still has %s: remove them with Remove… to rename it", a.Name, strings.Join(left, ", "))
}

// checkEnvFile has compose read the app's spec when it links an env file:
// compose reads the file again at every run and interpolates it, so a
// missing file, a stray $ or a malformed line fails there, and is better
// said now than in a build.
func (l *Launcher) checkEnvFile(ctx context.Context, a apps.App) error {
	if a.EnvFile == "" {
		return nil
	}
	if err := a.CheckFiles(); err != nil {
		return err
	}
	spec, err := apps.Spec(a)
	if err != nil {
		return err
	}
	if err := l.files.CheckSpec(ctx, a.Project(), spec); err != nil {
		if errors.Is(err, compose.ErrNoCLI) || ctx.Err() != nil {
			return err
		}
		return fmt.Errorf("compose cannot use the env file %s: %s", a.EnvFile, envFileReason(err))
	}
	return nil
}

// envFileReason keeps what compose said about an env file without any of
// its values: compose quotes the rest of a line it cannot read (`line 3:
// unterminated quoted value "<value>`, `Invalid template: "<value>"`), so
// the reason ends before the first quote, after the "failed to read
// <path>:" compose puts first.
func envFileReason(err error) string {
	msg := err.Error()
	if _, after, ok := strings.Cut(msg, "failed to read "); ok {
		_, msg, _ = strings.Cut(after, ": ")
	} else if _, after, ok := strings.Cut(msg, "docker compose config: "); ok {
		msg = after
	}
	if i := strings.IndexAny(msg, "\"'`"); i >= 0 {
		msg = msg[:i]
	}
	msg = strings.TrimRight(strings.TrimSpace(msg), ":")
	if msg == "" {
		return "compose cannot read it"
	}
	return strings.ToLower(msg[:1]) + msg[1:]
}

// CheckPorts says which host ports of the run form are taken: published
// by a running container that is not app id's, or answering a short TCP
// dial on the loopback addresses. The app's own published ports are left
// out, since its running container answers on them. It never listens.
func (l *Launcher) CheckPorts(ctx context.Context, id string, ports []apps.Port) ([]apps.PortWarning, error) {
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return nil, err
	}
	mine := map[string]bool{}
	if id != "" {
		a, err := l.store.App(id)
		if err != nil && !errors.Is(err, apps.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			for _, c := range appContainers(cs, a) {
				mine[c.ID] = true
			}
		}
	}
	published := map[string]string{}
	own := map[string]bool{}
	for _, c := range cs {
		mine := mine[c.ID]
		if c.State != "running" {
			continue
		}
		for _, p := range c.Ports {
			if p.PublicPort == 0 {
				continue
			}
			key := strconv.Itoa(int(p.PublicPort)) + "/" + p.Type
			if mine {
				own[key] = true
			} else {
				published[key] = c.Name
			}
		}
	}
	return apps.PortWarnings(ctx, ports, published, own, l.answers), nil
}

// ErrNotBuilt means an app's image is not there to run: it was never
// built, or it was removed.
var ErrNotBuilt = errors.New("the image is not built")

// RunApp runs app id: action is app-up (Build & Run), app-rebuild
// (Rebuild & restart), app-build (Build only, Build image), app-run (Run
// the image that is there, which replaces a container of an older one),
// app-start or app-stop. Start and stop go through the Docker API, so they
// work once the build folder is gone; the rest need it, and a linked env
// file, which compose reads again at every one.
func (l *Launcher) RunApp(ctx context.Context, id, action string) (Run, error) {
	if !slices.Contains([]string{AppUp, AppRebuild, AppBuild, AppRunImage, AppStart, AppStop}, action) {
		return Run{}, fmt.Errorf("unknown app action: %s", action)
	}
	a, err := l.store.App(id)
	if err != nil {
		return Run{}, err
	}
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return Run{}, err
	}
	if err := apps.NameConflict(a.Name, a.ID, labelsOf(cs)); err != nil {
		return Run{}, err
	}
	run := AppRun{Action: action}
	switch action {
	case AppUp, AppRebuild, AppBuild, AppRunImage:
		if err := l.checkEnvFile(ctx, a); err != nil {
			return Run{}, err
		}
	}
	switch action {
	case AppUp, AppRebuild, AppBuild:
		started := time.Now()
		run.After = func(ctx context.Context, line func(string)) error {
			// The build worked; a failed write only loses the stale hint.
			_ = l.store.MarkBuilt(id, started, a)
			if action == AppBuild {
				if img, err := l.appImage(ctx, a); err == nil && img.Outdated {
					line("The container still runs the previous image: Restart to use the new image, in the ⋯ menu")
				} else if err == nil && img.SettingsChanged {
					line("The container still runs with the previous settings: Restart to apply them, in the ⋯ menu")
				}
			}
			return nil
		}
	case AppRunImage:
		img, err := l.appImage(ctx, a)
		if err != nil {
			return Run{}, err
		}
		if img.ID == "" {
			return Run{}, fmt.Errorf("%w: %s is not there, use Build & Run", ErrNotBuilt, a.Image())
		}
	case AppStart, AppStop:
		run.Steps = func(ctx context.Context, line func(string)) error {
			return l.startStop(ctx, a, action == AppStart, line)
		}
	}
	return l.runner.RunApp(a, run)
}

// AppImage is the image of a Dockerfile app as its ⋯ menu shows it.
type AppImage struct {
	// ID is the image <name>-app when it carries the app's label; empty
	// when it is not built.
	ID string `json:"id"`
	// Outdated says a container of the app runs another image than ID: a
	// build replaced the image after the container was created, and the
	// container needs recreating to use it.
	Outdated bool `json:"outdated"`
	// SettingsChanged says a container of the app was created with other
	// run settings than the saved ones (apps.SettingsLabel), as after
	// Build only with new settings. A container from before Berth set the
	// label counts as current.
	SettingsChanged bool `json:"settingsChanged"`
	// BuildChanged says the build settings changed after the last build
	// (apps.BuildChanged): a restart without building cannot apply them.
	BuildChanged bool `json:"buildChanged"`
}

// AppImage looks up the image of app id and whether its containers run it.
func (l *Launcher) AppImage(ctx context.Context, id string) (AppImage, error) {
	a, err := l.store.App(id)
	if err != nil {
		return AppImage{}, err
	}
	return l.appImage(ctx, a)
}

func (l *Launcher) appImage(ctx context.Context, a apps.App) (AppImage, error) {
	id, err := l.docker.LabelledImage(ctx, a.Image(), apps.Label, a.ID)
	if err != nil || id == "" {
		return AppImage{}, err
	}
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return AppImage{}, err
	}
	stamp, err := apps.SettingsStamp(a)
	if err != nil {
		return AppImage{}, err
	}
	out := AppImage{ID: id, BuildChanged: apps.BuildChanged(a)}
	for _, c := range appReplicas(cs, a) {
		if c.ImageID != "" && strings.TrimPrefix(c.ImageID, "sha256:") != strings.TrimPrefix(id, "sha256:") {
			out.Outdated = true
		}
		if s := c.Labels[apps.SettingsLabel]; s != "" && s != stamp {
			out.SettingsChanged = true
		}
	}
	return out, nil
}

// Dockerfiles lists the Dockerfiles the run form offers for the build
// context dir, with current, the app's own, always among them.
func (l *Launcher) Dockerfiles(dir, current string) (apps.DockerfileChoices, error) {
	return apps.FindDockerfiles(dir, current)
}

func (l *Launcher) startStop(ctx context.Context, a apps.App, start bool, line func(string)) error {
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return err
	}
	mine := appReplicas(cs, a)
	if len(mine) == 0 {
		return fmt.Errorf("%s has no container: use Build & Run", a.Name)
	}
	var errs []error
	for _, c := range mine {
		if start {
			line("Starting " + c.Name)
			err = l.docker.Start(ctx, c.ID)
		} else {
			line("Stopping " + c.Name)
			err = l.docker.Stop(ctx, c.ID)
		}
		if docker.IsNotFound(err) {
			// Removed between the list and the call.
			line(c.Name + " is gone")
			continue
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", c.Name, err))
			continue
		}
		if start {
			line("Started " + c.Name)
		} else {
			line("Stopped " + c.Name)
		}
	}
	return errors.Join(errs...)
}

// AppResources is what removing a Dockerfile app can delete: its
// containers, its project's networks, the volumes that are its own, and its
// image when Berth built it.
type AppResources struct {
	docker.ProjectResources
	// Image is the app's image name when the image is there and carries the
	// app's label; empty otherwise.
	Image   string `json:"image"`
	ImageID string `json:"imageId"`
	// ImageUsers are the containers outside the app that use the image: it
	// stays while they are there.
	ImageUsers []string `json:"imageUsers"`
}

// AppResources finds what removing app id can delete, for the confirmation
// before RemoveApp: the containers labelled with the app, the networks of
// its project, the volumes those containers mount or that carry its project
// label, and its image with the containers outside the app that use it.
func (l *Launcher) AppResources(ctx context.Context, id string) (AppResources, error) {
	a, err := l.store.App(id)
	if err != nil {
		return AppResources{}, err
	}
	res, err := l.docker.ProjectResources(ctx, a.Name)
	if err != nil {
		return AppResources{}, err
	}
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return AppResources{}, err
	}
	mine := map[string]bool{}
	for _, c := range appContainers(cs, a) {
		mine[c.ID] = true
	}
	res.Containers = slices.DeleteFunc(res.Containers, func(c docker.ProjectContainer) bool { return !mine[c.ID] })
	mounted := map[string]bool{}
	for _, c := range res.Containers {
		for _, v := range c.Volumes {
			mounted[v] = true
		}
	}
	// A named volume is among the project's resources only by its project
	// label; an anonymous one counts only when the app's containers mount it.
	res.Volumes = slices.DeleteFunc(res.Volumes, func(v docker.ProjectVolume) bool { return v.Anonymous && !mounted[v.Name] })
	out := AppResources{ProjectResources: res, ImageUsers: []string{}}
	if out.ImageID, err = l.docker.LabelledImage(ctx, a.Image(), apps.Label, a.ID); err != nil {
		return AppResources{}, err
	}
	if out.ImageID != "" {
		out.Image = a.Image()
		out.ImageUsers = imageUsers(cs, out.ImageID, mine)
	}
	return out, nil
}

// imageUsers are the names of the containers in cs, other than skip, that
// use image id.
func imageUsers(cs []docker.Container, id string, skip map[string]bool) []string {
	id = strings.TrimPrefix(id, "sha256:")
	users := []string{}
	for _, c := range cs {
		if !skip[c.ID] && strings.TrimPrefix(c.ImageID, "sha256:") == id {
			users = append(users, c.Name)
		}
	}
	slices.Sort(users)
	return users
}

// AppRemoval is what the remove confirmation showed and the user kept.
type AppRemoval struct {
	ContainerIDs []string `json:"containerIds"`
	NetworkIDs   []string `json:"networkIds"`
	VolumeNames  []string `json:"volumeNames"`
	RemoveImage  bool     `json:"removeImage"`
	// Forget also deletes the app's run settings from Berth.
	Forget bool `json:"forget"`
}

// RemoveApp removes exactly what sel names, after checking that each item
// is app id's, through the Docker API in the order RemoveProject uses
// (containers, networks, volumes), then the image's name, then forgets the
// app when sel says so. It needs no compose file and no build folder, and
// cannot touch another project of the same name. An image another
// container uses stays, and a failure to remove the image still forgets
// the app; the run then ends with that error.
func (l *Launcher) RemoveApp(ctx context.Context, id string, sel AppRemoval) (Run, error) {
	a, err := l.store.App(id)
	if err != nil {
		return Run{}, err
	}
	res, err := l.AppResources(ctx, id)
	if err != nil {
		return Run{}, err
	}
	if err := checkSelection(a.Name, sel, res); err != nil {
		return Run{}, err
	}
	removeImage := sel.RemoveImage && res.ImageID != ""
	if len(sel.ContainerIDs)+len(sel.NetworkIDs)+len(sel.VolumeNames) == 0 && !removeImage && !sel.Forget {
		return Run{}, errors.New("nothing selected to remove")
	}
	run := AppRun{Action: AppRemove}
	run.Steps = func(ctx context.Context, line func(string)) error {
		if len(sel.ContainerIDs)+len(sel.NetworkIDs)+len(sel.VolumeNames) > 0 {
			line("Removing " + counted(len(sel.ContainerIDs), len(sel.NetworkIDs), len(sel.VolumeNames)))
			if err := l.docker.RemoveProject(ctx, sel.ContainerIDs, sel.NetworkIDs, sel.VolumeNames); err != nil {
				return err
			}
		}
		var imageErr error
		if removeImage {
			var removed bool
			if removed, imageErr = l.removeImage(ctx, res, line); removed && !sel.Forget {
				// Nothing is built any more: the app offers Build & Run,
				// not Run.
				_ = l.store.ClearBuilt(id)
			}
		}
		if sel.Forget {
			if err := l.store.DeleteApp(id); err != nil && !errors.Is(err, apps.ErrNotFound) {
				return errors.Join(imageErr, err)
			}
			line("Deleted the run settings of " + a.Name)
		}
		if imageErr != nil {
			return imageErr
		}
		line("Removed")
		return nil
	}
	return l.runner.RunApp(a, run)
}

// removeImage removes the app's image by its name, unless a container still
// uses it: those the run did not remove, looked up again now. It reports
// whether the image went.
func (l *Launcher) removeImage(ctx context.Context, res AppResources, line func(string)) (bool, error) {
	cs, err := l.docker.Containers(ctx)
	if err != nil {
		return false, err
	}
	if users := imageUsers(cs, res.ImageID, nil); len(users) > 0 {
		verb := "uses"
		if len(users) > 1 {
			verb = "use"
		}
		line(fmt.Sprintf("Kept the image %s: %s %s it", res.Image, strings.Join(users, ", "), verb))
		return false, nil
	}
	line("Removing image " + res.Image)
	if err := l.docker.RemoveImageRef(ctx, res.Image, res.ImageID); err != nil {
		return false, err
	}
	return true, nil
}

// checkSelection refuses anything in sel that is not among res: an ID the
// frontend made up, or an object that changed hands since the dialog.
func checkSelection(name string, sel AppRemoval, res AppResources) error {
	for _, id := range sel.ContainerIDs {
		if !slices.ContainsFunc(res.Containers, func(c docker.ProjectContainer) bool { return c.ID == id }) {
			return fmt.Errorf("container %s is not part of %s: refresh and try again", shortID(id), name)
		}
	}
	for _, id := range sel.NetworkIDs {
		if !slices.ContainsFunc(res.Networks, func(n docker.ProjectNetwork) bool { return n.ID == id }) {
			return fmt.Errorf("network %s is not part of %s: refresh and try again", shortID(id), name)
		}
	}
	for _, v := range sel.VolumeNames {
		if !slices.ContainsFunc(res.Volumes, func(p docker.ProjectVolume) bool { return p.Name == v }) {
			return fmt.Errorf("volume %s is not part of %s: refresh and try again", v, name)
		}
	}
	return nil
}

// appContainers are the containers of app a: its label and its project, on
// a container compose created. The image can carry both labels too, so a
// container someone ran from it has them without being the app's.
func appContainers(cs []docker.Container, a apps.App) []docker.Container {
	var out []docker.Container
	for _, c := range cs {
		if c.Labels[apps.Label] == a.ID && docker.ContainerProject(c.Labels) == a.Name {
			out = append(out, c)
		}
	}
	return out
}

// appReplicas are the containers of app a that run its service: what Start,
// Stop and the outdated check are about.
func appReplicas(cs []docker.Container, a apps.App) []docker.Container {
	return slices.DeleteFunc(appContainers(cs, a), func(c docker.Container) bool { return !docker.IsReplica(c.Labels) })
}

func labelsOf(cs []docker.Container) []map[string]string {
	out := make([]map[string]string, len(cs))
	for i, c := range cs {
		out[i] = c.Labels
	}
	return out
}

// counted says "1 container, 2 networks": the kinds with a count above 0.
func counted(containers, networks, volumes int) string {
	var parts []string
	for _, k := range []struct {
		n    int
		word string
	}{{containers, "container"}, {networks, "network"}, {volumes, "volume"}} {
		switch k.n {
		case 0:
		case 1:
			parts = append(parts, "1 "+k.word)
		default:
			parts = append(parts, fmt.Sprintf("%d %ss", k.n, k.word))
		}
	}
	return strings.Join(parts, ", ")
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
