package logs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

const (
	serviceLabel = "com.docker.compose.service"
	replicaLabel = "com.docker.compose.container-number"
)

const (
	// maxProjectLine is the longest line of the merged view; longer ones are
	// split. A row of it is already far wider than any window.
	maxProjectLine = 32 << 10
	// maxOpen is how many container logs a project's stream or export reads
	// at once. Every running container holds one request open.
	maxOpen = 50
	// maxHistory is how many of them read their last lines at the same time.
	maxHistory = 8
	// catchUpTail bounds what a reader asks for between the end of the
	// history and the start of following, or between two runs of a container.
	// Without it the Engine would scan the whole log for the start time.
	catchUpTail = 10_000
	// catchUpSlack covers stdout and stderr lines written microseconds out of
	// order; lines read before are left out by their own stream's time.
	catchUpSlack = 10 * time.Millisecond

	// lineHold is how long a line waits for older lines of other containers.
	lineHold = 50 * time.Millisecond
	// historyOverlap is how much of the end of the history waits for the first
	// flush of live lines: the containers' histories end at slightly
	// different moments, and what one wrote until the last of them ended
	// comes with its live lines.
	historyOverlap = 500 * time.Millisecond
	// historyWait is how long the first lines wait for a slow container.
	historyWait = 5 * time.Second
)

var (
	// historyLimits bounds the lines read back when the view opens, over all
	// containers.
	historyLimits = limits{lines: 30_000, bytes: 8 << 20}
	// flushLimits bounds the lines sent every flushEvery. A project that
	// writes faster loses lines, and the view says how many.
	flushLimits = limits{lines: 3000, bytes: 1 << 20}
	// batchLimits bounds one batch; a flush sends as many as it needs.
	batchLimits = limits{lines: 1000, bytes: 512 << 10}
)

// Source is one container of a followed project.
type Source struct {
	// Index names the container in ProjectLine.Src, for this stream only.
	Index int    `json:"index"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	// Service is the compose service, and Replica its container number. A
	// container of docker compose run, or of a hook, has 0.
	Service string `json:"service"`
	Replica int    `json:"replica"`
	// Cut says that older lines than the ones sent were left out, because
	// all the containers together went over the limit.
	Cut bool `json:"cut"`
	// Waiting says that Berth already follows as many containers as it does
	// at once, so this one waits until another stops.
	Waiting bool `json:"waiting"`
	// Gone says that the container was removed.
	Gone bool `json:"gone"`
	// Error is why its log cannot be read.
	Error string `json:"error"`
}

// ProjectLine is a line of the merged log. Its Seq grows by one over all
// containers, in the order the lines are sent.
type ProjectLine struct {
	Line
	// Src is the Index of the container that wrote it.
	Src int `json:"src"`
}

// ProjectBatch is what FollowProject sends: the containers when one of them
// changed, then lines.
type ProjectBatch struct {
	// Sources, unless nil, are all the containers. A removed one is among
	// them, as Gone, at least until its last lines are sent.
	Sources []Source      `json:"sources"`
	Lines   []ProjectLine `json:"lines"`
	// Skipped is how many lines were left out right before Lines, because
	// the project writes faster than the view shows.
	Skipped int `json:"skipped"`
	// Ready says that the last lines of the containers were read; until
	// then the view has nothing to show.
	Ready bool `json:"ready"`
}

// ListContainers returns the containers on the Engine, stopped ones too.
type ListContainers func(ctx context.Context) ([]docker.Container, error)

// FollowProject passes the last tail lines of every container of a compose
// project to emit, then new lines as they arrive, until ctx is cancelled,
// which returns nil. Containers that appear, start again or go away while it
// runs are told by Observe. It fails only when list does; a container whose
// log cannot be read gets its Source.Error.
//
// Order: the history is sorted by timestamp. New lines are sent at most
// every 100 ms, each at least 50 ms after it reached Berth, so lines of
// different containers are in order when Docker delivered them less than
// 50 ms apart; one that comes later than that goes to the end. Lines of one
// container always keep the order of its log. A quiet container never holds
// back the others.
func (s *Service) FollowProject(ctx context.Context, project string, tail int, list ListContainers, emit func(ProjectBatch)) error {
	if tail <= 0 || tail > catchUpTail {
		tail = catchUpTail
	}
	ctx, cancel := context.WithCancel(ctx)
	f := &follower{
		svc:     s,
		project: project,
		tail:    tail,
		emit:    emit,
		sources: make(map[string]*source),
		pending: newMerger(),
		limits:  historyLimits,
		msgs:    make(chan message, 64),
		reading: make(chan struct{}, maxHistory),
		wake:    make(chan struct{}, 1),
	}
	// Before the list, so nothing that happens after it is missed.
	s.mu.Lock()
	s.followed[f] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.followed, f)
		s.mu.Unlock()
		cancel()
		f.readers.Wait()
	}()

	cs, err := list(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	f.run(ctx, cs)
	return nil
}

// Observe tells the followed projects about a container event. It does not
// block. Events missed while the Engine was away are not made up for: the
// view opens again once Docker is back.
func (s *Service) Observe(m events.Message) {
	switch m.Action {
	case events.ActionCreate, events.ActionStart, events.ActionRename, events.ActionDestroy:
	default:
		return
	}
	project := docker.ContainerProject(m.Actor.Attributes)
	if project == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for f := range s.followed {
		if f.project == project {
			f.observe(m)
		}
	}
}

// source is what a follower keeps of a container.
type source struct {
	Source
	// open says that a reader runs, and history that it still reads the last
	// lines the view starts with.
	open, history bool
	// again says that the container started once more while open: the reader
	// may still be at the end of the earlier run.
	again bool
	// next is what to read once there is room, when Waiting.
	next readRequest
	// seen is the time of the last line read of stdout and of stderr.
	seen map[string]time.Time
}

type readRequest struct {
	// history first reads the last lines to their end, so that the follower
	// knows when it has them all.
	history bool
	// follow goes on with new lines.
	follow bool
	tail   int
	// since leaves out everything before it.
	since time.Time
	// seen leaves out what an earlier reader already sent, by stream.
	seen map[string]time.Time
}

type message struct {
	src  *source
	kind messageKind
	line Line
	at   time.Time
	err  error
}

type messageKind int

const (
	gotLine messageKind = iota
	gotHistory
	gotEnd
)

// follower is one FollowProject call. All but queue belongs to the
// goroutine in run; readers talk to it through msgs.
type follower struct {
	svc     *Service
	project string
	tail    int
	emit    func(ProjectBatch)

	sources map[string]*source
	// waiting holds the sources without a reader for want of room.
	waiting []*source
	indexes int
	opened  int
	changed bool
	pending *merger
	skipped int
	seq     uint64
	// limits are what the next flush may send: the first one still sends
	// history.
	limits limits
	// newest is the latest timestamp of any line: the Engine's clock.
	newest time.Time

	msgs    chan message
	reading chan struct{}
	readers sync.WaitGroup

	wake  chan struct{}
	mu    sync.Mutex
	queue []events.Message
}

func (f *follower) observe(m events.Message) {
	f.mu.Lock()
	f.queue = append(f.queue, m)
	f.mu.Unlock()
	select {
	case f.wake <- struct{}{}:
	default:
	}
}

func (f *follower) run(ctx context.Context, cs []docker.Container) {
	f.start(ctx, cs)
	f.send(nil, false)

	slow := time.NewTimer(historyWait)
	defer slow.Stop()
	var timer *time.Timer
	var timerC <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()

	ready := false
	for {
		if !ready && !f.readingHistory() {
			ready = true
			f.flushHistory()
		}
		// While the history is read only changed containers are sent.
		if timerC == nil && (f.changed || ready && len(f.pending.lines) > 0) {
			timer = time.NewTimer(f.svc.flushEvery)
			timerC = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case m := <-f.msgs:
			f.receive(ctx, m, ready)
		case <-f.wake:
			f.mu.Lock()
			queue := f.queue
			f.queue = nil
			f.mu.Unlock()
			for _, m := range queue {
				f.apply(ctx, m)
			}
		case <-slow.C:
			if !ready {
				ready = true
				f.flushHistory()
			}
		case now := <-timerC:
			timerC = nil
			if ready {
				f.flush(now)
			} else {
				f.send(nil, false)
			}
		}
	}
}

// start opens the containers that exist when the view opens. Stopped ones
// come first: their logs end, which makes room for the running ones.
func (f *follower) start(ctx context.Context, cs []docker.Container) {
	mine := slices.DeleteFunc(slices.Clone(cs), func(c docker.Container) bool {
		return docker.ContainerProject(c.Labels) != f.project
	})
	slices.SortFunc(mine, func(a, b docker.Container) int {
		return cmp.Or(
			cmp.Compare(a.Labels[serviceLabel], b.Labels[serviceLabel]),
			cmp.Compare(replicaOf(a.Labels), replicaOf(b.Labels)),
			cmp.Compare(a.Name, b.Name),
		)
	})
	var running []*source
	for _, c := range mine {
		src := f.add(c.ID, c.Name, c.Labels)
		switch c.State {
		case "created":
			// It never ran: no log yet.
		case "exited", "dead":
			f.open(ctx, src, readRequest{history: true, tail: f.tail})
		default:
			running = append(running, src)
		}
	}
	for _, src := range running {
		f.open(ctx, src, readRequest{history: true, follow: true, tail: f.tail})
	}
}

func (f *follower) add(id, name string, labels map[string]string) *source {
	src := &source{
		Source: Source{Index: f.indexes, ID: id, Name: name, Service: labels[serviceLabel], Replica: replicaOf(labels)},
		seen:   make(map[string]time.Time),
	}
	f.indexes++
	f.sources[id] = src
	f.changed = true
	return src
}

// replicaOf returns the container number of a service's own container, and 0
// for one of docker compose run or of a hook.
func replicaOf(labels map[string]string) int {
	if !docker.IsReplica(labels) {
		return 0
	}
	n, _ := strconv.Atoi(labels[replicaLabel])
	return n
}

// open starts a reader for src, or puts src in line for one.
func (f *follower) open(ctx context.Context, src *source, req readRequest) {
	if f.opened >= maxOpen {
		src.next = req
		if !src.Waiting {
			src.Waiting = true
			f.waiting = append(f.waiting, src)
			f.changed = true
		}
		return
	}
	if src.Error != "" || src.Waiting {
		src.Error, src.Waiting = "", false
		f.changed = true
	}
	f.opened++
	src.open, src.again, src.history = true, false, req.history
	req.seen = make(map[string]time.Time, len(src.seen))
	for stream, at := range src.seen {
		req.seen[stream] = at
		if from := at.Add(-catchUpSlack); from.After(req.since) {
			req.since = from
		}
	}
	id := src.ID
	f.readers.Go(func() {
		err := f.read(ctx, src, id, req)
		f.post(ctx, message{src: src, kind: gotEnd, err: err})
	})
}

// apply updates the containers after an event.
func (f *follower) apply(ctx context.Context, m events.Message) {
	id, labels := m.Actor.ID, m.Actor.Attributes
	src := f.sources[id]
	if m.Action == events.ActionDestroy {
		if src == nil {
			return
		}
		src.Gone, f.changed = true, true
		if src.Waiting {
			src.Waiting = false
			f.waiting = slices.DeleteFunc(f.waiting, func(w *source) bool { return w == src })
		}
		return
	}
	if src == nil {
		src = f.add(id, labels["name"], labels)
	}
	switch m.Action {
	case events.ActionRename:
		// Compose makes the new container of a recreate under another name.
		src.Name, f.changed = labels["name"], true
	case events.ActionStart:
		if src.open {
			src.again = true
			return
		}
		f.open(ctx, src, readRequest{follow: true, tail: f.catchUp(src)})
	}
}

// catchUp is how many lines to read back of a container that started while
// the view is open: all there are after what was read, within bounds.
func (f *follower) catchUp(src *source) int {
	if len(src.seen) > 0 {
		return catchUpTail
	}
	return f.tail
}

func (f *follower) receive(ctx context.Context, m message, ready bool) {
	src := m.src
	switch m.kind {
	case gotLine:
		if !m.at.IsZero() {
			src.seen[m.line.Stream] = m.at
			if m.at.After(f.newest) {
				f.newest = m.at
			}
		}
		f.pending.add(src.Index, m.line, m.at, time.Now())
		// Twice the limit, so that the work of cutting is shared by many
		// lines.
		if !ready && f.pending.over(historyLimits, 2) {
			f.cutHistory()
		} else if ready && f.pending.over(f.limits, 2) {
			n, _ := f.pending.cut(f.limits)
			f.skipped += n
		}
	case gotHistory:
		src.history = false
	case gotEnd:
		src.open, src.history = false, false
		f.opened--
		// A container that was removed meanwhile is no error.
		if m.err != nil && !errdefs.IsNotFound(m.err) && !src.Gone {
			src.Error, f.changed = reason(m.err), true
		}
		if src.again && !src.Gone {
			f.open(ctx, src, readRequest{follow: true, tail: f.catchUp(src)})
		}
		for len(f.waiting) > 0 && f.opened < maxOpen {
			next := f.waiting[0]
			f.waiting = f.waiting[1:]
			req := next.next
			if ready && req.history {
				// Its old lines would come after newer ones: go on from here.
				req.history, req.since = false, f.newest
			}
			f.open(ctx, next, req)
		}
	}
}

// reason is err without the container's ID, which the Source already names.
func reason(err error) string {
	if inner := errors.Unwrap(err); inner != nil {
		err = inner
	}
	return err.Error()
}

func (f *follower) readingHistory() bool {
	for _, src := range f.sources {
		if src.history {
			return true
		}
	}
	return false
}

func (f *follower) cutHistory() {
	_, from := f.pending.cut(historyLimits)
	for _, src := range f.sources {
		if from[src.Index] && !src.Cut {
			src.Cut, f.changed = true, true
		}
	}
}

func (f *follower) flushHistory() {
	f.cutHistory()
	f.send(f.pending.takeUntil(f.newest.Add(-historyOverlap)), true)
}

func (f *follower) flush(now time.Time) {
	n, _ := f.pending.cut(f.limits)
	f.skipped += n
	f.limits = flushLimits
	if lines := f.pending.take(now.Add(-lineHold)); len(lines) > 0 || f.changed {
		f.send(lines, true)
	}
}

// send emits lines in batches, the first with the containers that changed
// and with the count of skipped lines.
func (f *follower) send(lines []ProjectLine, ready bool) {
	b := ProjectBatch{Sources: f.takeChanged(), Ready: ready}
	if len(lines) > 0 {
		b.Skipped, f.skipped = f.skipped, 0
	}
	for {
		n, bytes := 0, 0
		for n < len(lines) && n < batchLimits.lines && bytes < batchLimits.bytes {
			f.seq++
			lines[n].Seq = f.seq
			bytes += lineOverhead + len(lines[n].Text)
			n++
		}
		b.Lines, lines = lines[:n:n], lines[n:]
		f.emit(b)
		if len(lines) == 0 {
			return
		}
		b = ProjectBatch{Ready: ready}
	}
}

// takeChanged returns every container when one of them changed, and forgets
// the removed ones once their last lines are sent.
func (f *follower) takeChanged() []Source {
	if !f.changed {
		return nil
	}
	f.changed = false
	out := make([]Source, 0, len(f.sources))
	for id, src := range f.sources {
		out = append(out, src.Source)
		if src.Gone && !src.open && !f.pending.holds(src.Index) {
			delete(f.sources, id)
			delete(f.pending.last, src.Index)
		}
	}
	slices.SortFunc(out, func(a, b Source) int { return cmp.Compare(a.Index, b.Index) })
	return out
}

// post hands m to run, unless ctx ends first.
func (f *follower) post(ctx context.Context, m message) bool {
	select {
	case f.msgs <- m:
		return true
	case <-ctx.Done():
		return false
	}
}

// read reads the log of a container as req says and posts its lines.
//
// The history is a request of its own: a followed log does not tell where
// its last lines end and new ones begin, and the view needs to know to sort
// the first by time. Following then starts a moment before the last line
// read, and drops by stream what it repeats.
func (f *follower) read(ctx context.Context, src *source, id string, req readRequest) error {
	tty, err := f.svc.hasTTY(ctx, id)
	if err != nil {
		return err
	}
	opts := client.ContainerLogsOptions{Tail: strconv.Itoa(req.tail)}
	if !req.since.IsZero() {
		opts.Since = req.since.Format(time.RFC3339Nano)
	}
	if req.history {
		select {
		case f.reading <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
		err := f.copy(ctx, src, id, tty, opts, req.seen)
		<-f.reading
		if err != nil || !req.follow {
			return err
		}
		if !f.post(ctx, message{src: src, kind: gotHistory}) {
			return nil
		}
		opts.Tail = strconv.Itoa(catchUpTail)
		for _, at := range req.seen {
			if from := at.Add(-catchUpSlack); from.After(req.since) {
				req.since = from
				opts.Since = from.Format(time.RFC3339Nano)
			}
		}
	}
	opts.Follow = req.follow
	return f.copy(ctx, src, id, tty, opts, req.seen)
}

// copy posts the lines of one request that are newer than seen, and moves
// seen on.
func (f *follower) copy(ctx context.Context, src *source, id string, tty bool, opts client.ContainerLogsOptions, seen map[string]time.Time) error {
	repeated := make(map[string]time.Time, len(seen))
	for stream, at := range seen {
		repeated[stream] = at
	}
	rc, err := f.svc.openLog(ctx, id, opts)
	if err != nil {
		return err
	}
	defer rc.Close()
	// Closing the body unblocks a pending read.
	defer context.AfterFunc(ctx, func() { _ = rc.Close() })()
	skipping := false
	return copyLines(rc, tty, maxProjectLine, func(l Line, at time.Time) bool {
		// The rest of a split line has no time and goes the way of its start.
		if !at.IsZero() {
			last, ok := repeated[l.Stream]
			skipping = ok && !at.After(last)
			if !skipping {
				seen[l.Stream] = at
			}
		}
		return skipping || f.post(ctx, message{src: src, kind: gotLine, line: l, at: at})
	})
}

// ExportSource names a container of a merged export: its ID and the label
// in front of its lines.
type ExportSource struct{ ID, Label string }

// ProjectSources picks the containers with the given IDs that belong to the
// compose project, labelled as docker compose logs does: service and
// container number, or the name of a container of docker compose run. An ID
// that is not one of them is an error, since its lines would be missing.
func ProjectSources(cs []docker.Container, project string, ids []string) ([]ExportSource, error) {
	var out []ExportSource
	for _, id := range ids {
		i := slices.IndexFunc(cs, func(c docker.Container) bool {
			return c.ID == id && docker.ContainerProject(c.Labels) == project
		})
		if i < 0 {
			return nil, fmt.Errorf("a chosen container is no longer in %s", project)
		}
		label := cs[i].Name
		if n := replicaOf(cs[i].Labels); n > 0 {
			label = cs[i].Labels[serviceLabel] + "-" + strconv.Itoa(n)
		}
		out = append(out, ExportSource{ID: id, Label: label})
	}
	return out, nil
}

// ExportProject writes the whole logs of the sources to w as one, in the
// order of the timestamps and in the format of docker compose logs -t. It
// reads them from Docker side by side and holds two lines of each.
func (s *Service) ExportProject(ctx context.Context, sources []ExportSource, w io.Writer) error {
	if len(sources) > maxOpen {
		return fmt.Errorf("export at most %d containers at once: %d are chosen", maxOpen, len(sources))
	}
	ctx, cancel := context.WithCancel(ctx)
	var readers sync.WaitGroup
	defer readers.Wait()
	defer cancel()

	type entry struct {
		line Line
		at   time.Time
	}
	type input struct {
		label string
		lines chan entry
		err   error // set before lines closes
		head  entry
	}
	width := 0
	for _, src := range sources {
		width = max(width, len(src.Label))
	}
	inputs := make([]*input, 0, len(sources))
	for _, src := range sources {
		in := &input{label: fmt.Sprintf("%-*s | ", width, src.Label), lines: make(chan entry)}
		inputs = append(inputs, in)
		readers.Go(func() {
			defer close(in.lines)
			rc, tty, err := s.open(ctx, src.ID, client.ContainerLogsOptions{Tail: "all"})
			if err != nil {
				in.err = err
				return
			}
			defer rc.Close()
			defer context.AfterFunc(ctx, func() { _ = rc.Close() })()
			in.err = copyLines(rc, tty, maxLine, func(l Line, at time.Time) bool {
				select {
				case in.lines <- entry{l, at}:
					return true
				case <-ctx.Done():
					return false
				}
			})
		})
	}

	// advance reads the next line of in and reports whether there is one.
	// Its time never goes below the line before, as in merger.
	advance := func(in *input) (bool, error) {
		e, ok := <-in.lines
		if !ok {
			if ctx.Err() != nil {
				return false, ctx.Err()
			}
			return false, in.err
		}
		if e.at.Before(in.head.at) {
			e.at = in.head.at
		}
		in.head = e
		return true, nil
	}
	open := inputs[:0:0]
	for _, in := range inputs {
		ok, err := advance(in)
		if err != nil {
			return fmt.Errorf("export logs: %w", err)
		}
		if ok {
			open = append(open, in)
		}
	}
	for len(open) > 0 {
		first := 0
		for i, in := range open {
			if in.head.at.Before(open[first].head.at) {
				first = i
			}
		}
		in := open[first]
		text := in.label
		if in.head.line.Time != "" {
			text += in.head.line.Time + " "
		}
		if _, err := io.WriteString(w, text+in.head.line.Text+"\n"); err != nil {
			return fmt.Errorf("export logs: %w", err)
		}
		ok, err := advance(in)
		if err != nil {
			return fmt.Errorf("export logs: %w", err)
		}
		if !ok {
			open = slices.Delete(open, first, first+1)
		}
	}
	return nil
}
