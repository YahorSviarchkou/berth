package notices

import (
	"context"
	"slices"
	"strconv"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

const (
	// batchWindow gathers the containers of a project that break together
	// into one entry. It opens with the first of them and is not extended,
	// so a restart loop cannot hold a report back.
	batchWindow = 2 * time.Second
	// recoveredAfter is how long a container that Docker restarts by itself
	// must have run for its next failure to be news again. It is longer than
	// Docker's longest wait between restarts (a minute) and than the usual
	// start-up timeouts (30 to 60 s), so a container that dies each time it
	// gives up on its database stays one entry; Docker's own measure, 10 s,
	// would not do.
	//
	// After a start by hand the next failure is news at once. Docker does
	// not say who started a container; somebody did when it has no restart
	// policy, or when its last exit was on request, which ends a policy's
	// restarts. A start by hand after on-failure used up its retries looks
	// like one more retry, so that failure stays quiet.
	recoveredAfter = 5 * time.Minute
	// stopGrace bounds how long a signal sent to a container explains its
	// exit: one that ignores the signal and fails days later has failed.
	stopGrace = 10 * time.Minute
	// inspectTimeout bounds the inspects of one batch.
	inspectTimeout = 5 * time.Second
)

// exitKilled is the exit code of a process ended by SIGKILL, which is also
// how the kernel ends one that ran out of memory.
const exitKilled = 137

// failed reports whether a container that nobody stopped failed, by its
// exit code. 130, 137 and 143 (128 + SIGINT, SIGKILL, SIGTERM) are an
// ordinary stop, the rule the list goes by: stopCodes and issueOf in
// frontend/src/lib/containers.ts, to be changed together with this one.
// Only here an out-of-memory event tells the 137 that is a failure.
func failed(code int, oom bool) bool {
	switch code {
	case 0, 130, 143:
		return false
	case exitKilled:
		return oom
	}
	return true
}

// endsContainer reports whether a kill event's signal asks the process to
// end: SIGINT, SIGQUIT, SIGKILL or SIGTERM. Others, such as a SIGHUP to
// reload, do not excuse a later failure. An image may name any signal as
// its stop signal; docker stop then still sends a stop event.
func endsContainer(signal string) bool {
	switch signal {
	case "2", "3", "9", "15":
		return true
	}
	return false
}

// Inspector is the part of the Docker client a Service uses; tests pass a
// fake.
type Inspector interface {
	ContainerInspect(ctx context.Context, id string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
}

var _ Inspector = (*client.Client)(nil)

// watched is what the Service remembers of a container something happened
// to. A container that is only created, started and stopped has none.
type watched struct {
	// stopAt is when somebody asked it to stop, zero when nobody did since
	// it started; oom says it ran out of memory since then.
	stopAt time.Time
	oom    bool
	// stopped says that it was stopped on request, so the next start is by
	// hand.
	stopped bool
	// exited says that it ended by itself, so its restart policy may start
	// it next; ownStop that Berth asked for its stop. Both are kept for the
	// activity of compose projects.
	exited, ownStop bool
	// unhealthy holds from an unhealthy event to the next healthy one, or
	// until events may have been lost: it may have recovered meanwhile.
	unhealthy bool

	// failures counts since the container last ran well or was started by
	// hand, failedAt is the last of them, and entry the entry that reports
	// them, empty before.
	failures int
	failedAt time.Time
	entry    string

	// checked says that the container was inspected, and kind what that
	// told.
	checked bool
	kind    containerKind
}

// containerKind is what the inspect of a container decides.
type containerKind struct {
	// ignored gives it no notice: it is gone, or in the user's terminal.
	ignored bool
	// restarts says that Docker starts it again by itself.
	restarts bool
}

// startedByHand reports whether every start of the container is by hand:
// it is known to have no restart policy.
func (w *watched) startedByHand() bool {
	return w.checked && !w.kind.restarts
}

// batchKey names what one entry gathers: containers of a project, or one
// standalone container, that broke in the same way.
type batchKey struct {
	kind        Kind
	project     string
	containerID string
}

type batch struct {
	batchKey
	due     time.Time
	members []member
}

// member is a container in a batch or an entry.
type member struct {
	id, name string
	// code, oom and failures describe a KindFailed member.
	code     int
	oom      bool
	failures int
}

// Handle takes one event of the /events stream. It returns at once and may
// be called before Run.
//
// The order Docker 29 sends: kill, then die for docker kill; kill, stop,
// die for docker stop, with stop and die at the same moment, and older
// Engines send stop last; the same and then start for docker restart; oom,
// then die for a container out of memory, which sends no kill. A restart
// policy sends die and start each time. docker stop between two attempts
// sends only stop.
func (s *Service) Handle(m events.Message) {
	if m.Type != events.ContainerEventType || m.Actor.ID == "" {
		return
	}
	id := m.Actor.ID
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.containers[id]
	requested := w != nil && w.stopping(now)
	defer func() { s.trackLocked(m, requested, now) }()
	switch m.Action {
	case events.ActionKill:
		if endsContainer(m.Actor.Attributes["signal"]) {
			s.watchLocked(id).stopAt = now
		}
	case events.ActionStop:
		w = s.watchLocked(id)
		w.stopAt, w.stopped = now, true
		// Its die came first: that was no failure.
		s.dropLocked(id, KindFailed)
	case events.ActionOOM:
		s.watchLocked(id).oom = true
	case events.ActionStart:
		if w != nil {
			w.stopAt, w.oom = time.Time{}, false
			if w.stopped {
				w.stopped, w.failures, w.entry = false, 0, ""
				// Whoever started it again has dealt with what is not
				// reported yet.
				s.dropLocked(id, KindFailed)
			}
		}
	case events.ActionUpdate:
		// docker update --restart changes the policy.
		if w != nil {
			w.checked = false
		}
	case events.ActionDie:
		s.dieLocked(m, now)
	case events.ActionDestroy:
		s.dropLocked(id, KindFailed)
		s.dropLocked(id, KindUnhealthy)
		delete(s.containers, id)
	case events.ActionHealthStatusHealthy:
		if w != nil {
			w.unhealthy = false
		}
	case events.ActionHealthStatusUnhealthy:
		w = s.watchLocked(id)
		// A check may fail while the container shuts down.
		if w.unhealthy || w.stopping(now) {
			return
		}
		w.unhealthy = true
		s.batchLocked(m, KindUnhealthy, member{}, now)
	}
}

// Missed says that events may be lost: the connection broke, or is back.
// What was known of stops and of memory no longer explains the next exit,
// and a container that was unhealthy may have recovered.
// Nothing is made up for what was missed, and an activity cut in half is
// dropped: the Engine also stops containers when it shuts down.
func (s *Service) Missed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.activities)
	for _, w := range s.containers {
		w.exited = w.exited || !w.stopped
		w.stopAt, w.oom, w.stopped = time.Time{}, false, false
		w.unhealthy = false
	}
}

func (w *watched) stopping(now time.Time) bool {
	return !w.stopAt.IsZero() && now.Sub(w.stopAt) < stopGrace
}

func (s *Service) watchLocked(id string) *watched {
	w := s.containers[id]
	if w == nil {
		w = &watched{}
		s.containers[id] = w
	}
	return w
}

func (s *Service) dieLocked(m events.Message, now time.Time) {
	id := m.Actor.ID
	stopping, oom := false, false
	if w := s.containers[id]; w != nil {
		stopping, oom = w.stopping(now), w.oom
		w.stopAt, w.oom = time.Time{}, false
		w.stopped = w.stopped || stopping
	}
	code, err := strconv.Atoi(m.Actor.Attributes["exitCode"])
	if err != nil || stopping || !failed(code, oom) {
		return
	}
	// docker compose run: the user has it in a terminal.
	if m.Actor.Attributes[docker.OneoffLabel] == "True" {
		return
	}
	w := s.watchLocked(id)
	if w.failures > 0 && ranFor(m, now.Sub(w.failedAt)) >= recoveredAfter {
		w.failures, w.entry = 0, ""
	}
	w.failures++
	w.failedAt = now
	s.batchLocked(m, KindFailed, member{code: code, oom: oom && code == exitKilled, failures: w.failures}, now)
}

// ranFor returns how long the container of a die event ran. Engines before
// 23 do not say; sinceLast, the time since its previous failure, is then
// the closest there is.
func ranFor(m events.Message, sinceLast time.Duration) time.Duration {
	if n, err := strconv.ParseInt(m.Actor.Attributes["execDuration"], 10, 64); err == nil {
		return time.Duration(n) * time.Second
	}
	return sinceLast
}

// batchLocked adds the container of m to the open batch of its project, or
// opens one.
func (s *Service) batchLocked(m events.Message, kind Kind, mem member, now time.Time) {
	mem.id, mem.name = m.Actor.ID, m.Actor.Attributes["name"]
	key := batchKey{kind: kind, project: docker.ContainerProject(m.Actor.Attributes)}
	if key.project == "" {
		key.containerID = mem.id
	}
	i := slices.IndexFunc(s.batches, func(b *batch) bool { return b.batchKey == key })
	if i < 0 {
		s.batches = append(s.batches, &batch{batchKey: key, due: now.Add(batchWindow)})
		i = len(s.batches) - 1
		s.poke()
	}
	b := s.batches[i]
	if at := slices.IndexFunc(b.members, func(o member) bool { return o.id == mem.id }); at >= 0 {
		b.members[at] = mem
	} else {
		b.members = append(b.members, mem)
	}
}

// dropLocked takes container id out of the batches of kind.
func (s *Service) dropLocked(id string, kind Kind) {
	for _, b := range s.batches {
		if b.kind == kind {
			b.members = slices.DeleteFunc(b.members, func(m member) bool { return m.id == id })
		}
	}
}

// nextDue returns when the next batch or activity is due. Batches are in
// the order they opened, and all wait as long.
func (s *Service) nextDue() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, due, ok := s.nextActivityLocked()
	if len(s.batches) > 0 && (!ok || s.batches[0].due.Before(due)) {
		return s.batches[0].due, true
	}
	return due, ok
}

// reportBatches turns the batches that are due into entries.
func (s *Service) reportBatches(ctx context.Context) {
	for {
		s.mu.Lock()
		if len(s.batches) == 0 || time.Now().Before(s.batches[0].due) {
			s.mu.Unlock()
			return
		}
		b := s.batches[0]
		s.batches = slices.Delete(s.batches, 0, 1)
		// Only a failure asks what kind of container it is.
		var ask []string
		if b.kind == KindFailed {
			for _, m := range b.members {
				if w := s.containers[m.id]; w != nil && !w.checked {
					ask = append(ask, m.id)
				}
			}
		}
		s.mu.Unlock()

		kinds := s.inspect(ctx, ask)

		s.mu.Lock()
		s.learnLocked(kinds)
		updated := s.recordLocked(b, time.Now())
		st := s.stateLocked()
		s.mu.Unlock()
		if updated {
			s.changed(Update{State: st})
		}
	}
}

// learnLocked keeps what inspect told.
func (s *Service) learnLocked(kinds map[string]containerKind) {
	for id, kind := range kinds {
		if w := s.containers[id]; w != nil {
			w.checked, w.kind = true, kind
		}
	}
}

// inspect asks Docker once about each container. To ignore are those that
// are gone, and those the user has in a terminal, started with --rm or with
// -it. A container Docker does not answer for in time is left out, and so
// reported: it did fail.
func (s *Service) inspect(ctx context.Context, ids []string) map[string]containerKind {
	if s.docker == nil || len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()
	kinds := make(map[string]containerKind, len(ids))
	for _, id := range ids {
		res, err := s.docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			if errdefs.IsNotFound(err) {
				kinds[id] = containerKind{ignored: true}
			}
			continue
		}
		var kind containerKind
		if hc := res.Container.HostConfig; hc != nil {
			kind.ignored = hc.AutoRemove
			kind.restarts = !hc.RestartPolicy.IsNone()
		}
		if cfg := res.Container.Config; cfg != nil && cfg.Tty && cfg.OpenStdin {
			kind.ignored = true
		}
		kinds[id] = kind
	}
	return kinds
}

// recordLocked puts the containers of b into entries: a container that is
// failing again into the one it has, the others together into a new one. It
// reports whether entries changed that show does not push.
func (s *Service) recordLocked(b *batch, now time.Time) bool {
	var news, again []member
	updated := false
	for _, m := range b.members {
		w := s.containers[m.id]
		// Removed while Docker was asked about it.
		if w == nil || b.kind == KindFailed && w.kind.ignored {
			continue
		}
		// Its policy was not known, or was another, when it was reported.
		if b.kind == KindFailed && w.entry != "" && w.startedByHand() {
			w.entry, m.failures = "", 1
		}
		switch {
		case b.kind != KindFailed || w.entry == "":
			news = append(news, m)
		case s.repeatLocked(w.entry, m, now):
			updated = true
		default:
			// Its entry was cleared or pushed out while it keeps failing.
			again = append(again, m)
		}
	}
	if len(again) > 0 {
		s.reportLocked(b, again, now, true)
		updated = true
	}
	if len(news) > 0 {
		s.reportLocked(b, news, now, false)
	}
	return updated
}

// reportLocked adds an entry about members.
func (s *Service) reportLocked(b *batch, members []member, now time.Time, quiet bool) {
	e := &entry{
		Notice:  Notice{Kind: b.kind, Problem: true, Project: b.project},
		members: members,
	}
	if len(members) == 1 {
		e.ContainerID = members[0].id
		e.subject = string(b.kind) + "-container-" + members[0].id
	} else {
		e.subject = string(b.kind) + "-project-" + b.project
	}
	e.Text = containersText(b.kind, b.project, members)
	s.addLocked(e, now, quiet)
	if b.kind == KindFailed {
		for _, m := range members {
			w := s.containers[m.id]
			w.entry = e.ID
			// The next failure follows a start by hand: it starts anew.
			if w.startedByHand() {
				w.entry, w.failures = "", 0
			}
		}
	}
}

// repeatLocked updates member m of entry id and moves the entry up, with
// no news: the unread count, the toast and the desktop notification stay
// as they are. It reports false when the entry is gone.
func (s *Service) repeatLocked(id string, m member, now time.Time) bool {
	i := s.indexOf(id)
	if i < 0 {
		return false
	}
	e := s.items[i]
	for j := range e.members {
		if e.members[j].id == m.id {
			e.members[j] = m
		}
	}
	e.At = now.UnixMilli()
	e.Text = containersText(e.Kind, e.Project, e.members)
	s.items = slices.Insert(slices.Delete(s.items, i, i+1), 0, e)
	s.rev++
	return true
}
