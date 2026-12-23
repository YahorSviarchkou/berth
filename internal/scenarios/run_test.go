package scenarios

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

// fakeCompose records the commands a Runner runs. Up blocks while block is
// set, until its context ends, and then returns afterCancel, or the
// context's error when that is nil.
type fakeCompose struct {
	mu       sync.Mutex
	services []compose.Service
	calls    []string
	upErr    error
	stopErr  error
	block    bool
	// afterCancel stands for what compose returns when it ends after the
	// cancel; errFinished means it finished fine anyway.
	afterCancel error
	started     chan struct{}
}

func (f *fakeCompose) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeCompose) Services(context.Context, compose.Project) ([]compose.Service, error) {
	f.record("services")
	return f.services, nil
}

func (f *fakeCompose) Up(ctx context.Context, _ compose.Project, services []string, onLine func(string)) error {
	f.record("up " + strings.Join(services, " "))
	onLine("Container up")
	if f.block {
		close(f.started)
		<-ctx.Done()
		if f.afterCancel == errFinished {
			return nil
		}
		if f.afterCancel != nil {
			return f.afterCancel
		}
		return ctx.Err()
	}
	return f.upErr
}

func (f *fakeCompose) UpAll(_ context.Context, _ compose.Project, onLine func(string)) error {
	f.record("up all")
	onLine("Container up")
	return f.upErr
}

func (f *fakeCompose) Stop(_ context.Context, _ compose.Project, services []string, onLine func(string)) error {
	f.record("stop " + strings.Join(services, " "))
	onLine("Container stopped")
	return f.stopErr
}

func (f *fakeCompose) UpSpec(ctx context.Context, p compose.Project, spec []byte, opts compose.UpOptions, onLine func(string)) error {
	f.record(fmt.Sprintf("up spec %s build=%v recreate=%v %d bytes", p.Name, !opts.NoBuild, opts.Recreate, len(spec)))
	onLine("Container up")
	return f.specRun(ctx)
}

func (f *fakeCompose) BuildSpec(ctx context.Context, p compose.Project, spec []byte, onLine func(string)) error {
	f.record(fmt.Sprintf("build spec %s %d bytes", p.Name, len(spec)))
	onLine("Image built")
	return f.specRun(ctx)
}

func (f *fakeCompose) specRun(ctx context.Context) error {
	if f.block {
		// A build in flight until the run is cancelled.
		close(f.started)
		<-ctx.Done()
		return ctx.Err()
	}
	return f.upErr
}

var errFinished = errors.New("finished")

type recorder struct {
	mu    sync.Mutex
	lines []string
	done  chan Done
}

func newRunner(t *testing.T, f *fakeCompose) (*Runner, *recorder) {
	t.Helper()
	rec := &recorder{done: make(chan Done, 4)}
	r := NewRunner(f, func(o Output) {
		rec.mu.Lock()
		rec.lines = append(rec.lines, o.Lines...)
		rec.mu.Unlock()
	}, func(d Done) { rec.done <- d })
	t.Cleanup(r.Shutdown)
	return r, rec
}

func (rec *recorder) wait(t *testing.T) Done {
	t.Helper()
	select {
	case d := <-rec.done:
		return d
	case <-time.After(5 * time.Second):
		t.Fatal("the run did not end")
		return Done{}
	}
}

// shop: web needs auth and cache, auth needs db; worker is separate.
var shop = []compose.Service{
	{Name: "auth", DependsOn: []string{"db"}},
	{Name: "cache"},
	{Name: "db"},
	{Name: "web", DependsOn: []string{"auth", "cache"}},
	{Name: "worker"},
}

func scenario(t *testing.T, services []string, stopOthers bool) Scenario {
	return Scenario{ID: "s1", Name: "auth", Project: project(t, "shop"), Services: services, StopOthers: stopOthers}
}

func TestRunnerUp(t *testing.T) {
	tests := []struct {
		name       string
		services   []string
		stopOthers bool
		calls      []string
		line       string
	}{
		{"plain", []string{"auth"}, false, []string{"services", "up auth"}, ""},
		{"exclusive stops first", []string{"auth"}, true, []string{"services", "stop cache web worker", "up auth"}, "Stopping the other services: cache, web, worker"},
		{"exclusive, nothing else", []string{"web", "worker"}, true, []string{"services", "up web worker"}, ""},
		{"missing services skipped", []string{"auth", "gone"}, false, []string{"services", "up auth"}, "Skipped, not in the compose files: gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeCompose{services: shop}
			r, rec := newRunner(t, f)
			run, err := r.Up(scenario(t, tt.services, tt.stopOthers))
			if err != nil {
				t.Fatal(err)
			}
			if run.ScenarioID != "s1" || run.Project != "shop" || run.Action != "up" || run.ID == "" {
				t.Errorf("Run = %+v", run)
			}
			d := rec.wait(t)
			if d.RunID != run.ID || d.Error != "" || d.Run != run {
				t.Errorf("Done = %+v", d)
			}
			if !reflect.DeepEqual(f.calls, tt.calls) {
				t.Errorf("calls = %q, want %q", f.calls, tt.calls)
			}
			if tt.line != "" && !slices.Contains(rec.lines, tt.line) {
				t.Errorf("output %q misses %q", rec.lines, tt.line)
			}
			if !slices.Contains(rec.lines, "Container up") {
				t.Errorf("output %q misses the compose output", rec.lines)
			}
		})
	}
}

func TestRunnerErrors(t *testing.T) {
	f := &fakeCompose{services: shop, upErr: errors.New("docker compose up: pull access denied")}
	r, rec := newRunner(t, f)
	if _, err := r.Up(scenario(t, []string{"auth"}, false)); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.Error != "docker compose up: pull access denied" {
		t.Errorf("Done error = %q", d.Error)
	}

	// A failed stop of the others brings nothing up.
	f = &fakeCompose{services: shop, stopErr: errors.New("docker compose stop: boom")}
	r, rec = newRunner(t, f)
	if _, err := r.Up(scenario(t, []string{"auth"}, true)); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.Error != "docker compose stop: boom" {
		t.Errorf("Done error = %q", d.Error)
	}
	if !reflect.DeepEqual(f.calls, []string{"services", "stop cache web worker"}) {
		t.Errorf("calls = %q", f.calls)
	}

	f = &fakeCompose{services: shop}
	r, rec = newRunner(t, f)
	if _, err := r.Up(scenario(t, []string{"gone"}, false)); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); !strings.Contains(d.Error, "none of the scenario's services") {
		t.Errorf("Done error = %q", d.Error)
	}
}

// A cancel that arrives while compose is finishing anyway must not relabel
// the result.
func TestRunnerCancelKeepsTheResult(t *testing.T) {
	for _, tt := range []struct {
		name        string
		afterCancel error
		want        string
	}{
		{"finished", errFinished, ""},
		{"failed", errors.New("docker compose up: port is already allocated"), "docker compose up: port is already allocated"},
		{"cancelled", nil, ErrCancelled.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeCompose{services: shop, block: true, started: make(chan struct{}), afterCancel: tt.afterCancel}
			r, rec := newRunner(t, f)
			run, err := r.Up(scenario(t, []string{"auth"}, false))
			if err != nil {
				t.Fatal(err)
			}
			<-f.started
			r.Cancel(run.ID)
			if d := rec.wait(t); d.Error != tt.want {
				t.Errorf("Done error = %q, want %q", d.Error, tt.want)
			}
		})
	}
}

func TestRunnerStop(t *testing.T) {
	f := &fakeCompose{services: shop}
	r, rec := newRunner(t, f)
	run, err := r.Stop(scenario(t, []string{"auth", "gone", "web"}, true))
	if err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.Error != "" || run.Action != "stop" {
		t.Errorf("Done = %+v, Run = %+v", d, run)
	}
	// Only the scenario's own services: db and cache may serve others.
	if !reflect.DeepEqual(f.calls, []string{"services", "stop auth web"}) {
		t.Errorf("calls = %q", f.calls)
	}
}

func TestRunnerOnePerProjectAndCancel(t *testing.T) {
	f := &fakeCompose{services: shop, block: true, started: make(chan struct{})}
	r, rec := newRunner(t, f)
	sc := scenario(t, []string{"auth"}, false)
	run, err := r.Up(sc)
	if err != nil {
		t.Fatal(err)
	}
	<-f.started
	if runs := r.Runs(); len(runs) != 1 || runs[0] != run || run.Name != sc.Name || run.Action != "up" {
		t.Errorf("Runs = %+v, want the one %+v named %s", runs, run, sc.Name)
	}
	if _, err := r.Stop(sc); err == nil {
		t.Error("a second run of the same project started")
	}
	other := sc
	other.Project = project(t, "billing")
	if _, err := r.Stop(other); err != nil {
		t.Errorf("a run of another project was refused: %v", err)
	}
	rec.wait(t)

	if r.Cancel("nope") {
		t.Error("Cancel of an unknown run reported true")
	}
	if !r.Cancel(run.ID) {
		t.Error("Cancel of the running run reported false")
	}
	if d := rec.wait(t); d.RunID != run.ID || d.Error != ErrCancelled.Error() {
		t.Errorf("Done = %+v, want cancelled", d)
	}
	if runs := r.Runs(); len(runs) != 0 {
		t.Errorf("Runs after the end = %+v", runs)
	}
	// The project is free again.
	f.block = false
	if _, err := r.Up(sc); err != nil {
		t.Errorf("Up after the cancel: %v", err)
	}
	rec.wait(t)
}

func TestShutdownWaitsPastTheGrace(t *testing.T) {
	if shutdownWait <= compose.CancelGrace {
		t.Errorf("shutdownWait %v must be longer than the cancel grace %v", shutdownWait, compose.CancelGrace)
	}
}

func TestRunnerShutdown(t *testing.T) {
	f := &fakeCompose{services: shop, block: true, started: make(chan struct{})}
	r, rec := newRunner(t, f)
	if _, err := r.Up(scenario(t, []string{"auth"}, false)); err != nil {
		t.Fatal(err)
	}
	<-f.started
	r.Shutdown()
	if d := rec.wait(t); d.Error != ErrCancelled.Error() {
		t.Errorf("Done after Shutdown = %+v", d)
	}
	if _, err := r.Up(scenario(t, []string{"auth"}, false)); err == nil {
		t.Error("Up after Shutdown started a run")
	}
}

func TestRunnerBatchTimer(t *testing.T) {
	r := NewRunner(nil, nil, nil)
	r.flushEvery = 20 * time.Millisecond
	got := make(chan []string, 4)
	r.onOutput = func(o Output) { got <- o.Lines }
	lines := make(chan string)
	done := make(chan struct{})
	go func() {
		r.pump("1", lines)
		close(done)
	}()
	lines <- "a"
	lines <- "b"
	select {
	case b := <-got:
		if !reflect.DeepEqual(b, []string{"a", "b"}) {
			t.Errorf("batch = %q", b)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the batch was not sent after flushEvery")
	}
	close(lines)
	<-done
	select {
	case b := <-got:
		t.Errorf("an empty pump sent %q", b)
	default:
	}
}

func TestRunnerBatches(t *testing.T) {
	r := NewRunner(nil, nil, nil)
	r.batchSize = 3
	r.flushEvery = time.Hour
	var batches [][]string
	r.onOutput = func(o Output) { batches = append(batches, o.Lines) }
	lines := make(chan string, 10)
	for _, l := range []string{"1", "2", "3", "4", "5"} {
		lines <- l
	}
	close(lines)
	r.pump("7", lines)
	if want := [][]string{{"1", "2", "3"}, {"4", "5"}}; !reflect.DeepEqual(batches, want) {
		t.Errorf("batches = %q, want %q", batches, want)
	}
}

func TestRunnerUpAll(t *testing.T) {
	f := &fakeCompose{services: shop}
	r, rec := newRunner(t, f)
	p := project(t, "shop")
	run, err := r.UpAll(p)
	if err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); d.Error != "" || run.Action != "up-all" || run.ScenarioID != "" || run.Project != "shop" {
		t.Errorf("Done = %+v, Run = %+v", d, run)
	}
	// A plain up -d: compose picks the services, nothing is read or stopped.
	if !reflect.DeepEqual(f.calls, []string{"up all"}) {
		t.Errorf("calls = %q", f.calls)
	}

	f = &fakeCompose{upErr: errors.New("every service of shop is behind a profile that is not enabled")}
	r, rec = newRunner(t, f)
	if _, err := r.UpAll(p); err != nil {
		t.Fatal(err)
	}
	if d := rec.wait(t); !strings.Contains(d.Error, "behind a profile") {
		t.Errorf("Done error = %q", d.Error)
	}

	// One run per project, whatever kind.
	f = &fakeCompose{services: shop, block: true, started: make(chan struct{})}
	r, rec = newRunner(t, f)
	if _, err := r.Up(scenario(t, []string{"auth"}, false)); err != nil {
		t.Fatal(err)
	}
	<-f.started
	if _, err := r.UpAll(p); err == nil {
		t.Error("Up all ran next to a scenario of the same project")
	}
	r.Shutdown()
	rec.wait(t)
}

// Whoever has to know what Berth does itself learns of a run before its
// first command, and not at all of one that is refused.
func TestOnStartComesFirst(t *testing.T) {
	f := &fakeCompose{block: true, started: make(chan struct{})}
	r, rec := newRunner(t, f)
	var got []Run
	r.OnStart = func(run Run) {
		f.record("start " + run.Project)
		got = append(got, run)
	}
	a := dockerApp(t, "notes")
	run, err := r.RunApp(a, AppRun{Action: AppStop, Steps: func(ctx context.Context, _ func(string)) error {
		f.record("stop")
		return f.specRun(ctx)
	}})
	if err != nil {
		t.Fatal(err)
	}
	<-f.started
	if _, err := r.UpAll(compose.Project{Name: "notes"}); err == nil {
		t.Error("a second run of the project was let in")
	}
	r.Cancel(run.ID)
	rec.wait(t)
	if len(got) != 1 || got[0] != run {
		t.Errorf("told of %+v, want %+v", got, run)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if want := []string{"start notes", "stop"}; !slices.Equal(f.calls, want) {
		t.Errorf("order %v, want %v", f.calls, want)
	}
}
