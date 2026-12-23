package scenarios

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

const (
	defaultFlushEvery = 100 * time.Millisecond
	defaultBatchSize  = 200
	// shutdownWait bounds how long Shutdown waits for cancelled commands:
	// longer than a command's grace before it is killed, so no compose
	// process is left writing into a pipe that is gone.
	shutdownWait = compose.CancelGrace + 2*time.Second
)

// Compose is the part of the compose CLI a Runner uses; tests pass a fake.
type Compose interface {
	Services(ctx context.Context, p compose.Project) ([]compose.Service, error)
	Up(ctx context.Context, p compose.Project, services []string, onLine func(string)) error
	Stop(ctx context.Context, p compose.Project, services []string, onLine func(string)) error
	UpAll(ctx context.Context, p compose.Project, onLine func(string)) error
	UpSpec(ctx context.Context, p compose.Project, spec []byte, opts compose.UpOptions, onLine func(string)) error
	BuildSpec(ctx context.Context, p compose.Project, spec []byte, onLine func(string)) error
}

var _ Compose = (*compose.CLI)(nil)

// Output is the payload of the scenario:output event: new lines of output
// of run RunID.
type Output struct {
	RunID string   `json:"runId"`
	Lines []string `json:"lines"`
}

// Done is the payload of the scenario:done event: run RunID ended. Error is
// empty on success and "cancelled" when the run was cancelled.
type Done struct {
	RunID string `json:"runId"`
	Error string `json:"error"`
	// Run is the run that ended, for Go only: the frontend knows it by ID.
	Run Run `json:"-"`
}

// Run names a started run.
type Run struct {
	ID         string `json:"id"`
	ScenarioID string `json:"scenarioId"`
	// AppID names the Dockerfile app of an app run.
	AppID string `json:"appId"`
	// Name is the scenario's name, the project's for Up all, or the app's.
	Name    string `json:"name"`
	Project string `json:"project"`
	// Action is "up", "stop" or "up-all" for compose projects, one of the
	// App actions for Dockerfile apps.
	Action string `json:"action"`
}

// ErrCancelled is the Done error of a cancelled run.
var ErrCancelled = errors.New("cancelled")

// Runner runs scenarios through the compose CLI, at most one run per
// project at a time. A run lives only while its commands run: nothing of it
// stays in the background once it has sent its Done.
type Runner struct {
	compose  Compose
	onOutput func(Output)
	onDone   func(Done)

	// OnStart, when set before the first run, gets every run before it does
	// anything; its Done follows.
	OnStart func(Run)

	// Unexported so tests can make batching deterministic.
	flushEvery time.Duration
	batchSize  int

	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.Mutex
	next      uint64
	byProject map[string]*active
	wg        sync.WaitGroup
}

type active struct {
	run    Run
	cancel context.CancelFunc
}

// NewRunner returns a Runner over c that sends the output of runs to
// onOutput in batches and their end to onDone.
func NewRunner(c Compose, onOutput func(Output), onDone func(Done)) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{
		compose:    c,
		onOutput:   onOutput,
		onDone:     onDone,
		flushEvery: defaultFlushEvery,
		batchSize:  defaultBatchSize,
		ctx:        ctx,
		cancel:     cancel,
		byProject:  make(map[string]*active),
	}
}

// Up brings up the services of sc and what they depend on, skipping
// services the compose files no longer define. With StopOthers it first
// stops the rest of the project, so a variant that takes the same port as
// a running one can start.
func (r *Runner) Up(sc Scenario) (Run, error) {
	return r.start(Run{ScenarioID: sc.ID, Name: sc.Name, Project: sc.Project.Name, Action: "up"}, func(ctx context.Context, line func(string)) error {
		return r.up(ctx, sc, line)
	})
}

// Stop stops the services of sc; the services they depend on keep running,
// since other scenarios may share them.
func (r *Runner) Stop(sc Scenario) (Run, error) {
	return r.start(Run{ScenarioID: sc.ID, Name: sc.Name, Project: sc.Project.Name, Action: "stop"}, func(ctx context.Context, line func(string)) error {
		return r.stop(ctx, sc, line)
	})
}

// UpAll brings up project p with a plain `docker compose up -d`: the
// services without a profile and those of the profiles COMPOSE_PROFILES
// enables, with what they depend on. Nothing is stopped, so it adds to what
// scenarios started.
func (r *Runner) UpAll(p compose.Project) (Run, error) {
	return r.start(Run{Name: p.Name, Project: p.Name, Action: "up-all"}, func(ctx context.Context, line func(string)) error {
		return r.upAll(ctx, p, line)
	})
}

// Runs returns the runs that are going, oldest first, so a window that
// was reloaded finds the runs it started before.
func (r *Runner) Runs() []Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Run, 0, len(r.byProject))
	for _, a := range r.byProject {
		out = append(out, a.run)
	}
	slices.SortFunc(out, func(a, b Run) int {
		x, _ := strconv.ParseUint(a.ID, 10, 64)
		y, _ := strconv.ParseUint(b.ID, 10, 64)
		return cmp.Compare(x, y)
	})
	return out
}

// Cancel cancels run id; it reports false when no such run is going.
func (r *Runner) Cancel(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, a := range r.byProject {
		if a.run.ID == id {
			a.cancel()
			return true
		}
	}
	return false
}

// Shutdown cancels every run and waits a little for the commands to stop.
func (r *Runner) Shutdown() {
	r.cancel()
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(shutdownWait):
	}
}

// Busy reports whether a run of project is going.
func (r *Runner) Busy(project string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byProject[project] != nil
}

// AppBusy reports whether a run of Dockerfile app id is going, under
// whatever name it started.
func (r *Runner) AppBusy(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.appRun(id) != nil
}

func (r *Runner) appRun(id string) *active {
	if id == "" {
		return nil
	}
	for _, a := range r.byProject {
		if a.run.AppID == id {
			return a
		}
	}
	return nil
}

// start starts run, whose ID it fills in, unless its project has a run
// going, or for an app run, the app has one under another name: a renamed
// app must not build beside the build of its old name.
func (r *Runner) start(run Run, steps func(ctx context.Context, line func(string)) error) (Run, error) {
	project := run.Project
	r.mu.Lock()
	if r.ctx.Err() != nil {
		r.mu.Unlock()
		return Run{}, errors.New("berth is shutting down")
	}
	if a := r.byProject[project]; a != nil {
		r.mu.Unlock()
		return Run{}, fmt.Errorf("%s is busy with another run: wait for it or cancel it", project)
	}
	if a := r.appRun(run.AppID); a != nil {
		r.mu.Unlock()
		return Run{}, fmt.Errorf("%s is busy with another run: wait for it or cancel it", a.run.Project)
	}
	r.next++
	ctx, cancel := context.WithCancel(r.ctx)
	run.ID = strconv.FormatUint(r.next, 10)
	a := &active{run: run, cancel: cancel}
	r.byProject[project] = a
	r.wg.Add(1)
	r.mu.Unlock()
	if r.OnStart != nil {
		r.OnStart(run)
	}

	go func() {
		defer r.wg.Done()
		defer cancel()
		lines := make(chan string, 256)
		pumped := make(chan struct{})
		go func() {
			defer close(pumped)
			r.pump(a.run.ID, lines)
		}()
		err := steps(ctx, func(l string) { lines <- l })
		// Decided from what the steps returned: a cancel that came after
		// they finished or failed does not relabel the run.
		cancelled := errors.Is(err, context.Canceled)
		close(lines)
		<-pumped

		r.mu.Lock()
		delete(r.byProject, project)
		r.mu.Unlock()

		d := Done{RunID: a.run.ID, Run: a.run}
		if cancelled {
			d.Error = ErrCancelled.Error()
		} else if err != nil {
			d.Error = err.Error()
		}
		r.onDone(d)
	}()
	return a.run, nil
}

// pump sends lines in batches, flushEvery after the first line of a batch
// or at batchSize lines, from one goroutine so batches keep their order. A
// quiet command runs no timer.
func (r *Runner) pump(id string, lines <-chan string) {
	var (
		buf    []string
		timer  *time.Timer
		timerC <-chan time.Time
	)
	flush := func() {
		if timer != nil {
			timer.Stop()
			timer, timerC = nil, nil
		}
		if len(buf) > 0 {
			r.onOutput(Output{RunID: id, Lines: buf})
			buf = nil
		}
	}
	for {
		select {
		case l, ok := <-lines:
			if !ok {
				flush()
				return
			}
			buf = append(buf, l)
			if len(buf) >= r.batchSize {
				flush()
			} else if timer == nil {
				timer = time.NewTimer(r.flushEvery)
				timerC = timer.C
			}
		case <-timerC:
			flush()
		}
	}
}

// services returns the project's services and the scenario's services that
// are among them, saying which ones were skipped.
func (r *Runner) services(ctx context.Context, sc Scenario, line func(string)) ([]compose.Service, []string, error) {
	all, err := r.compose.Services(ctx, sc.Project)
	if err != nil {
		return nil, nil, err
	}
	present, missing := sc.split(all)
	if len(missing) > 0 {
		line("Skipped, not in the compose files: " + strings.Join(missing, ", "))
	}
	if len(present) == 0 {
		return nil, nil, errors.New("none of the scenario's services are in the compose files")
	}
	return all, present, nil
}

func (r *Runner) up(ctx context.Context, sc Scenario, line func(string)) error {
	all, present, err := r.services(ctx, sc, line)
	if err != nil {
		return err
	}
	if sc.StopOthers {
		keep := compose.DependencyClosure(all, present)
		var others []string
		for _, s := range all {
			if !slices.Contains(keep, s.Name) {
				others = append(others, s.Name)
			}
		}
		if len(others) > 0 {
			line("Stopping the other services: " + strings.Join(others, ", "))
			if err := r.compose.Stop(ctx, sc.Project, others, line); err != nil {
				return err
			}
		}
	}
	line("Bringing up: " + strings.Join(present, ", "))
	return r.compose.Up(ctx, sc.Project, present, line)
}

func (r *Runner) stop(ctx context.Context, sc Scenario, line func(string)) error {
	_, present, err := r.services(ctx, sc, line)
	if err != nil {
		return err
	}
	line("Stopping: " + strings.Join(present, ", "))
	return r.compose.Stop(ctx, sc.Project, present, line)
}

func (r *Runner) upAll(ctx context.Context, p compose.Project, line func(string)) error {
	line("Bringing up the project as docker compose up -d does")
	return r.compose.UpAll(ctx, p, line)
}
