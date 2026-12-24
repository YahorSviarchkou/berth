package logs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// engine is a Docker Engine with logs: it answers tail, since and follow as
// the real one does. It is used from one synctest bubble, whose clock gives
// the timestamps.
type engine struct {
	containers map[string]*logged

	mu sync.Mutex
	// open and most count the log requests under way.
	open, most int
	requests   []client.ContainerLogsOptions
}

type logged struct {
	docker.Container
	err  error
	hang atomic.Bool

	mu  sync.Mutex
	log []entryLine
	// runs counts the starts: a followed log ends with the run.
	runs    int
	running bool
	// change is closed when the log grows or the container stops.
	change chan struct{}
}

type entryLine struct {
	at     time.Time
	stream stdcopy.StdType
	text   string
}

func newEngine() *engine { return &engine{containers: make(map[string]*logged)} }

func labels(service, number string) map[string]string {
	return map[string]string{
		docker.ProjectLabel: "shop",
		docker.OneoffLabel:  "False",
		serviceLabel:        service,
		replicaLabel:        number,
	}
}

func (e *engine) add(id, service, number, state string) *logged {
	c := &logged{
		Container: docker.Container{ID: id, Name: "shop-" + service + "-" + number, State: state, Labels: labels(service, number)},
		change:    make(chan struct{}),
		running:   state == "running",
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.containers[id] = c
	return c
}

func (e *engine) remove(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.containers, id)
}

func (e *engine) get(id string) *logged {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.containers[id]
}

func (e *engine) list(context.Context) ([]docker.Container, error) {
	var out []docker.Container
	for _, c := range e.containers {
		out = append(out, c.Container)
	}
	return out, nil
}

// write logs a line of now; no two lines get the same time.
func (c *logged) write(text string) {
	time.Sleep(time.Microsecond)
	c.writeAt(time.Now(), stdcopy.Stdout, text)
}

func (c *logged) writeAt(at time.Time, stream stdcopy.StdType, text string) {
	c.update(func() { c.log = append(c.log, entryLine{at, stream, text}) })
}

func (c *logged) set(state string) {
	c.State = state
	c.update(func() {
		c.running = state == "running"
		if c.running {
			c.runs++
		}
	})
}

func (c *logged) update(change func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	change()
	close(c.change)
	c.change = make(chan struct{})
}

// after returns the log from line n on, whether run still goes, and what to
// wait on for more.
func (c *logged) after(n, run int) ([]entryLine, bool, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.log[n:]), c.running && c.runs == run, c.change
}

// openRequests is how many log requests are under way.
func (e *engine) openRequests() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.open
}

func (c *logged) event(action events.Action) events.Message {
	attrs := map[string]string{"name": c.Name}
	for k, v := range c.Labels {
		attrs[k] = v
	}
	return events.Message{Type: events.ContainerEventType, Action: action, Actor: events.Actor{ID: c.ID, Attributes: attrs}}
}

func (e *engine) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if e.get(id) == nil {
		return client.ContainerInspectResult{}, errdefs.ErrNotFound
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{Config: &container.Config{}}}, nil
}

func (e *engine) ContainerLogs(_ context.Context, id string, opts client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	c := e.get(id)
	if c == nil {
		return nil, errdefs.ErrNotFound
	}
	if c.err != nil {
		return nil, c.err
	}
	e.mu.Lock()
	e.requests = append(e.requests, opts)
	e.open++
	e.most = max(e.most, e.open)
	e.mu.Unlock()

	from := 0
	c.mu.Lock()
	run := c.runs
	if n, err := strconv.Atoi(opts.Tail); err == nil {
		from = max(0, len(c.log)-n)
	}
	c.mu.Unlock()
	var since time.Time
	if opts.Since != "" {
		since, _ = time.Parse(time.RFC3339Nano, opts.Since)
	}
	r, w := io.Pipe()
	go func() {
		defer func() {
			// Before the end of the log is seen, which makes room for more.
			e.mu.Lock()
			e.open--
			e.mu.Unlock()
			w.Close()
		}()
		for c.hang.Load() {
			time.Sleep(time.Second)
		}
		for next := from; ; {
			lines, running, change := c.after(next, run)
			for _, l := range lines {
				if l.at.Before(since) {
					continue
				}
				if _, err := io.WriteString(w, frame(l.stream, l.at.UTC().Format("2006-01-02T15:04:05.000000000Z07:00")+" "+l.text+"\n")); err != nil {
					return
				}
			}
			next += len(lines)
			// As in the Engine: following a container that does not run ends
			// at once.
			if !opts.Follow || !running {
				return
			}
			<-change
		}
	}()
	return pipeBody{r}, nil
}

// view is what the frontend would hold.
type view struct {
	*engine
	svc     *Service
	mu      sync.Mutex
	batches []ProjectBatch
	sources map[int]Source
	// current are the containers of the last list, and orphans the lines of
	// others: the view could not name them.
	current []int
	orphans int
	lines   []string
	skipped int
	ready   bool
	err     error
	done    bool
}

// follow runs test beside a followed project. synctest fails it when a
// goroutine stays behind.
func follow(t *testing.T, tail int, e *engine, test func(v *view)) {
	t.Helper()
	v := &view{engine: e, svc: NewService(e), sources: make(map[int]Source)}
	ctx, cancel := context.WithCancel(t.Context())
	go func() {
		v.err = v.svc.FollowProject(ctx, "shop", tail, e.list, v.take)
		v.done = true
	}()
	synctest.Wait()
	test(v)
	cancel()
	// The followed fakes notice the closed pipe at their next line.
	synctest.Wait()
	for _, c := range e.containers {
		c.hang.Store(false)
		c.set("exited")
	}
	time.Sleep(2 * time.Second)
	synctest.Wait()
	if !v.done || v.err != nil {
		t.Errorf("FollowProject after cancel: done %v, %v", v.done, v.err)
	}
	if v.orphans != 0 {
		t.Errorf("%d lines of containers the view was not told about", v.orphans)
	}
	if len(v.svc.followed) != 0 {
		t.Error("the project is still followed after cancel")
	}
	if e.openRequests() != 0 {
		t.Errorf("%d requests left open", e.open)
	}
}

func (v *view) take(b ProjectBatch) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.batches = append(v.batches, b)
	if b.Sources != nil {
		v.current = nil
	}
	for _, s := range b.Sources {
		v.sources[s.Index] = s
		v.current = append(v.current, s.Index)
	}
	v.skipped += b.Skipped
	v.ready = b.Ready
	for _, l := range b.Lines {
		if !slices.Contains(v.current, l.Src) {
			v.orphans++
		}
		v.lines = append(v.lines, v.sources[l.Src].Service+strconv.Itoa(v.sources[l.Src].Replica)+" "+l.Text)
	}
}

func (v *view) source(id string) Source {
	for _, s := range v.sources {
		if s.ID == id {
			return s
		}
	}
	return Source{}
}

func (v *view) want(t *testing.T, lines ...string) {
	t.Helper()
	if !slices.Equal(v.lines, lines) {
		t.Fatalf("lines:\n%s\nwant:\n%s", strings.Join(v.lines, "\n"), strings.Join(lines, "\n"))
	}
}

// sleep lets d pass and everything it brings happen. The lock tells the race
// detector that take comes after what the test read before.
func (v *view) sleep(d time.Duration) {
	v.mu.Lock()
	v.mu.Unlock()
	time.Sleep(d)
	synctest.Wait()
}

func (v *view) settle() { v.sleep(300 * time.Millisecond) }

func TestFollowProjectSortsTheHistory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		api, db, job := e.add("a", "api", "1", "running"), e.add("d", "db", "1", "running"), e.add("j", "job", "1", "exited")
		start := time.Now().Add(-time.Hour)
		for i, c := range []*logged{db, api, job, db, api, job} {
			c.writeAt(start.Add(time.Duration(i)*time.Second), stdcopy.Stdout, strconv.Itoa(i))
		}
		other := e.add("o", "web", "1", "running")
		other.Labels[docker.ProjectLabel] = "other"
		other.write("not ours")

		follow(t, 100, e, func(v *view) {
			// The newest half second waits for what the others write while
			// the last history is read.
			v.want(t, "db1 0", "api1 1", "job1 2", "db1 3", "api1 4")
			v.settle()
			v.want(t, "db1 0", "api1 1", "job1 2", "db1 3", "api1 4", "job1 5")
			if !v.ready || len(v.sources) != 3 {
				t.Fatalf("ready %v, sources %+v", v.ready, v.sources)
			}
			if v.batches[0].Ready || len(v.batches[0].Sources) != 3 || len(v.batches[0].Lines) != 0 {
				t.Fatalf("the containers must come before the history: %+v", v.batches[0])
			}
			if e.openRequests() != 2 {
				t.Fatalf("%d requests open, want one for each running container", e.open)
			}
		})
	})
}

func TestFollowProjectTailIsPerContainer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		quiet, chatty := e.add("q", "quiet", "1", "exited"), e.add("c", "chatty", "1", "running")
		quiet.writeAt(time.Now().Add(-time.Hour), stdcopy.Stdout, "old")
		for i := range 10 {
			chatty.writeAt(time.Now().Add(-time.Minute+time.Duration(i)*time.Second), stdcopy.Stdout, strconv.Itoa(i))
		}
		follow(t, 2, e, func(v *view) {
			v.settle()
			v.want(t, "quiet1 old", "chatty1 8", "chatty1 9")
		})
	})
}

func TestFollowProjectLiveLines(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		api, db := e.add("a", "api", "1", "running"), e.add("d", "db", "1", "running")
		quiet := e.add("q", "quiet", "1", "running")
		follow(t, 100, e, func(v *view) {
			// api's line is older, but reaches Berth 30 ms after db's.
			older := time.Now()
			db.writeAt(older.Add(time.Millisecond), stdcopy.Stdout, "second")
			time.Sleep(30 * time.Millisecond)
			api.writeAt(older, stdcopy.Stderr, "first")
			v.sleep(170 * time.Millisecond)
			// Nothing waits for quiet, which writes no line at all.
			v.want(t, "api1 first", "db1 second")

			// Within a container the log's order wins over the timestamps.
			now := time.Now()
			api.writeAt(now.Add(time.Microsecond), stdcopy.Stdout, "a")
			api.writeAt(now, stdcopy.Stderr, "b")
			v.settle()
			v.want(t, "api1 first", "db1 second", "api1 a", "api1 b")

			seq := uint64(0)
			for _, b := range v.batches {
				for _, l := range b.Lines {
					if seq++; l.Seq != seq {
						t.Fatalf("seq %d, want %d", l.Seq, seq)
					}
				}
			}
			n := len(v.batches)
			v.sleep(time.Minute)
			if len(v.batches) != n {
				t.Fatalf("a quiet project sent %d more batches", len(v.batches)-n)
			}
			_ = quiet
		})
	})
}

// Lines written between the end of the history and the start of following
// must come once.
func TestFollowProjectHandover(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		api := e.add("a", "api", "1", "running")
		at := time.Now()
		api.writeAt(at, stdcopy.Stdout, "out 1")
		api.writeAt(at.Add(time.Microsecond), stdcopy.Stderr, "err 1")
		svc := NewService(e)
		f := &follower{svc: svc, msgs: make(chan message, 10), reading: make(chan struct{}, 1)}
		ctx, cancel := context.WithCancel(t.Context())
		var got []string
		go func() {
			for m := range f.msgs {
				switch m.kind {
				case gotLine:
					got = append(got, m.line.Text)
				case gotHistory:
					got = append(got, "|")
				}
			}
		}()
		done := make(chan struct{})
		// Before following starts: the stream of out is a little behind err's.
		f.reading <- struct{}{}
		go func() {
			defer close(done)
			_ = f.read(ctx, &source{}, "a", readRequest{history: true, follow: true, tail: 10, seen: map[string]time.Time{}})
		}()
		synctest.Wait()
		<-f.reading
		synctest.Wait()
		api.writeAt(at.Add(500*time.Nanosecond), stdcopy.Stdout, "out 2")
		api.writeAt(at.Add(time.Second), stdcopy.Stderr, "err 2")
		synctest.Wait()
		if want := []string{"out 1", "err 1", "|", "out 2", "err 2"}; !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
		last := e.requests[len(e.requests)-1]
		if !last.Follow || last.Tail == "all" || last.Since == "" {
			t.Errorf("following would read the whole log: %+v", last)
		}
		cancel()
		api.set("exited")
		<-done
		close(f.msgs)
	})
}

func TestFollowProjectContainersComeAndGo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		api := e.add("a", "api", "1", "running")
		api.write("one")
		follow(t, 100, e, func(v *view) {
			// Restarted: stop and start reach Berth together.
			api.set("exited")
			api.set("running")
			v.svc.Observe(api.event(events.ActionStart))
			api.write("two")
			v.settle()
			v.want(t, "api1 one", "api1 two")

			// Stopped: the view waits, without a request, and goes on.
			api.write("bye")
			api.set("exited")
			v.settle()
			if e.openRequests() != 0 {
				t.Fatalf("%d requests open for a stopped project", e.open)
			}
			api.set("running")
			api.write("three")
			v.svc.Observe(api.event(events.ActionStart))
			v.settle()
			v.want(t, "api1 one", "api1 two", "api1 bye", "api1 three")

			// A new replica, and a container of another project.
			second := e.add("b", "api", "2", "created")
			v.svc.Observe(second.event(events.ActionCreate))
			v.settle()
			if s := v.source("b"); s.Service != "api" || s.Replica != 2 {
				t.Fatalf("created container = %+v", s)
			}
			second.set("running")
			second.write("hello")
			v.svc.Observe(second.event(events.ActionStart))
			other := e.add("x", "web", "1", "running")
			other.Labels[docker.ProjectLabel] = "other"
			v.svc.Observe(other.event(events.ActionStart))
			v.settle()
			if v.lines[len(v.lines)-1] != "api2 hello" || len(v.sources) != 2 {
				t.Fatalf("lines %q, sources %+v", v.lines, v.sources)
			}

			// Recreated: the old one goes, the new one takes its name.
			second.set("exited")
			v.svc.Observe(second.event(events.ActionDestroy))
			e.remove("b")
			fresh := e.add("c", "api", "2", "created")
			fresh.Name = "0f_shop-api-2"
			v.svc.Observe(fresh.event(events.ActionCreate))
			fresh.Name = "shop-api-2"
			v.svc.Observe(fresh.event(events.ActionRename))
			fresh.set("running")
			fresh.write("again")
			v.svc.Observe(fresh.event(events.ActionStart))
			v.settle()
			if !v.source("b").Gone || v.source("c").Name != "shop-api-2" {
				t.Fatalf("sources %+v", v.sources)
			}
			// Gone before its lines could be read out, as with run --rm.
			job := e.add("j", "job", "0", "running")
			job.Labels[docker.OneoffLabel] = "True"
			v.svc.Observe(job.event(events.ActionStart))
			job.write("short")
			synctest.Wait()
			job.set("exited")
			v.svc.Observe(job.event(events.ActionDestroy))
			v.settle()
			if v.lines[len(v.lines)-1] != "job0 short" {
				t.Fatalf("lines %q", v.lines)
			}
			v.lines = v.lines[:len(v.lines)-1]
			if v.lines[len(v.lines)-1] != "api2 again" || v.source("b").Error != "" {
				t.Fatalf("lines %q, sources %+v", v.lines, v.sources)
			}
		})
	})
}

func TestFollowProjectUnreadableLog(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		e.add("a", "api", "1", "running").write("fine")
		e.add("n", "none", "1", "running").err = errors.New("configured logging driver does not support reading")
		follow(t, 100, e, func(v *view) {
			v.settle()
			v.want(t, "api1 fine")
			if got := v.source("n").Error; got != "configured logging driver does not support reading" {
				t.Fatalf("error = %q", got)
			}
		})
	})
}

func TestFollowProjectSlowContainerDoesNotHoldTheView(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		e.add("a", "api", "1", "running").write("fine")
		e.add("h", "hung", "1", "running").hang.Store(true)
		follow(t, 100, e, func(v *view) {
			if v.ready {
				t.Fatal("ready before every history was read")
			}
			v.sleep(historyWait)
			v.settle()
			v.want(t, "api1 fine")
		})
	})
}

func TestFollowProjectBoundsRequests(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		for i := range maxOpen + 5 {
			e.add(fmt.Sprintf("r%02d", i), fmt.Sprintf("run%02d", i), "1", "running").write("up")
			e.add(fmt.Sprintf("s%02d", i), fmt.Sprintf("job%02d", i), "1", "exited").write("done")
		}
		follow(t, 100, e, func(v *view) {
			if e.most > maxOpen || e.openRequests() != maxOpen {
				t.Fatalf("%d requests open, %d at most; the limit is %d", e.open, e.most, maxOpen)
			}
			v.settle()
			waiting := 0
			for _, s := range v.sources {
				if s.Waiting {
					waiting++
				}
			}
			if waiting != 5 || len(v.lines) != 2*maxOpen+5 {
				t.Fatalf("%d waiting, %d lines", waiting, len(v.lines))
			}
			// One that stops makes room; the next goes on from here.
			e.containers["r00"].set("exited")
			v.settle()
			next := e.containers["r50"]
			next.write("now")
			v.settle()
			if v.source("r50").Waiting || v.lines[len(v.lines)-1] != "run501 now" || len(v.lines) != 2*maxOpen+6 {
				t.Fatalf("%+v, %d lines, last %q", v.source("r50"), len(v.lines), v.lines[len(v.lines)-1])
			}
		})
	})
}

func TestFollowProjectBoundsMemory(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		quiet, chatty := e.add("q", "quiet", "1", "running"), e.add("c", "chatty", "1", "running")
		quiet.writeAt(time.Now().Add(-time.Hour), stdcopy.Stdout, "keep me")
		long := strings.Repeat("x", 4000)
		for range 5000 {
			chatty.write(long)
		}
		follow(t, 5000, e, func(v *view) {
			v.settle()
			bytes, lines := 0, 0
			for _, b := range v.batches {
				size := 0
				for _, l := range b.Lines {
					size += lineOverhead + len(l.Text)
				}
				if size > batchLimits.bytes+maxProjectLine || len(b.Lines) > batchLimits.lines {
					t.Fatalf("a batch of %d lines, %d bytes", len(b.Lines), size)
				}
				bytes, lines = bytes+size, lines+len(b.Lines)
			}
			if bytes > historyLimits.bytes || bytes < historyLimits.bytes/2 {
				t.Fatalf("history of %d bytes in %d lines, limit %d", bytes, lines, historyLimits.bytes)
			}
			if v.lines[0] != "quiet1 keep me" {
				t.Fatal("the chatty container pushed out the quiet one")
			}
			if !v.source("c").Cut || v.source("q").Cut {
				t.Fatalf("sources %+v", v.sources)
			}

			// A burst: what does not fit is counted, and quiet still shows.
			v.lines, v.batches = nil, nil
			quiet.write("still here")
			chatty.update(func() {
				for i := range 10_000 {
					chatty.log = append(chatty.log, entryLine{time.Now(), stdcopy.Stdout, strconv.Itoa(i)})
				}
			})
			v.settle()
			if v.skipped == 0 || v.skipped+len(v.lines) != 10_001 {
				t.Fatalf("%d skipped, %d shown of 10001", v.skipped, len(v.lines))
			}
			if !slices.Contains(v.lines, "quiet1 still here") || v.lines[len(v.lines)-1] != "chatty1 9999" {
				t.Fatalf("the newest lines must stay; last %q", v.lines[len(v.lines)-1])
			}
		})
	})
}

func TestFollowProjectListFails(t *testing.T) {
	errDown := errors.New("down")
	s := NewService(newEngine())
	err := s.FollowProject(t.Context(), "shop", 1, func(context.Context) ([]docker.Container, error) { return nil, errDown }, func(ProjectBatch) {})
	if !errors.Is(err, errDown) || len(s.followed) != 0 {
		t.Fatalf("err = %v, %d followed", err, len(s.followed))
	}
}

func TestShare(t *testing.T) {
	tests := []struct {
		sizes map[int]int
		limit int
		want  int
	}{
		{nil, 10, 0},
		{map[int]int{1: 4, 2: 5}, 10, 5},
		{map[int]int{1: 100, 2: 100}, 10, 5},
		{map[int]int{1: 1, 2: 1, 3: 100}, 10, 8},
		{map[int]int{1: 1, 2: 50, 3: 100}, 11, 5},
	}
	for _, tt := range tests {
		if got := share(tt.sizes, tt.limit); got != tt.want {
			t.Errorf("share(%v, %d) = %d, want %d", tt.sizes, tt.limit, got, tt.want)
		}
	}
}

func TestExportProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		api, db := e.add("a", "api", "1", "running"), e.add("d", "database", "1", "exited")
		at := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
		api.writeAt(at, stdcopy.Stdout, "one")
		db.writeAt(at.Add(time.Second), stdcopy.Stderr, "two")
		api.writeAt(at.Add(2*time.Second), stdcopy.Stdout, "three")
		api.writeAt(at.Add(1500*time.Millisecond), stdcopy.Stderr, "four")

		cs, _ := e.list(t.Context())
		sources, err := ProjectSources(cs, "shop", []string{"a", "d"})
		if err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		if err := NewService(e).ExportProject(t.Context(), sources, &out); err != nil {
			t.Fatal(err)
		}
		want := `api-1      | 2026-12-24T10:00:00.000000000Z one
database-1 | 2026-12-24T10:00:01.000000000Z two
api-1      | 2026-12-24T10:00:02.000000000Z three
api-1      | 2026-12-24T10:00:01.500000000Z four
`
		if out.String() != want {
			t.Errorf("exported\n%swant\n%s", out.String(), want)
		}
		for _, o := range e.requests {
			if o.Follow || o.Tail != "all" {
				t.Errorf("options %+v", o)
			}
		}
	})
}

type failingWriter struct{ err error }

func (w failingWriter) Write([]byte) (int, error) { return 0, w.err }

// synctest fails these when a reader stays behind.
func TestExportProjectEndsItsReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newEngine()
		for i := range 3 {
			c := e.add(strconv.Itoa(i), "api", strconv.Itoa(i), "running")
			c.write("one")
			c.write("two")
		}
		sources := []ExportSource{{"0", "a"}, {"1", "b"}, {"2", "c"}}
		errFull := errors.New("disk full")
		if err := NewService(e).ExportProject(t.Context(), sources, failingWriter{errFull}); !errors.Is(err, errFull) {
			t.Errorf("err = %v", err)
		}
		e.containers["1"].err = errors.New("no log")
		if err := NewService(e).ExportProject(t.Context(), sources, io.Discard); err == nil {
			t.Error("a log that cannot be read must fail the export")
		}
		if err := NewService(e).ExportProject(t.Context(), make([]ExportSource, maxOpen+1), io.Discard); err == nil {
			t.Error("more containers than requests must fail")
		}
	})
}

func TestProjectSourcesRefusesOthers(t *testing.T) {
	run := docker.Container{ID: "r", Name: "shop-api-run-1", Labels: labels("api", "1")}
	run.Labels[docker.OneoffLabel] = "True"
	cs := []docker.Container{run, {ID: "x", Name: "x"}}
	got, err := ProjectSources(cs, "shop", []string{"r"})
	if err != nil || len(got) != 1 || got[0].Label != "shop-api-run-1" {
		t.Fatalf("got %+v, %v", got, err)
	}
	if _, err := ProjectSources(cs, "shop", []string{"r", "x"}); err == nil {
		t.Fatal("a container outside the project must be refused")
	}
}
