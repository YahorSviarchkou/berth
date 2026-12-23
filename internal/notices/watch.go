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
	// recoveredAfter is how long a container must have run for its next
	// failure to be news again. It is longer than Docker's longest wait
	// between restarts (a minute) and than the usual start-up timeouts
	// (30 to 60 s), so a container that dies each time it gives up on its
	// database stays one entry; Docker's own measure, 10 s, would not do.
	//
	// TODO(discuss): it also keeps a failure quiet that follows a start or a
	// restart by hand; the owner may want those to be news at once.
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
	// unhealthy holds from an unhealthy event to the next healthy one.
	unhealthy bool

	// failures counts since the container last ran well, failedAt is the
	// last of them, and entry the entry that reports them, empty before.
	failures int
	failedAt time.Time
	entry    string

	// checked and ignored hold the answer of the one inspect.
	checked, ignored bool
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
	switch m.Action {
	case events.ActionKill:
		if endsContainer(m.Actor.Attributes["signal"]) {
			s.watchLocked(id).stopAt = now
		}
	case events.ActionStop:
		s.watchLocked(id).stopAt = now
		// Its die came first: that was no failure.
		s.dropLocked(id, KindFailed)
	case events.ActionOOM:
		s.watchLocked(id).oom = true
	case events.ActionStart:
		if w != nil {
			w.stopAt, w.oom = time.Time{}, false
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

// Missed says that events may have been lost, after a reconnect. What was
// known of stops and of memory no longer explains the next exit. Nothing is
// made up for what was missed.
func (s *Service) Missed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.containers {
		w.stopAt, w.oom = time.Time{}, false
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

// nextBatch returns when the oldest batch is due. Batches are in the order
// they opened, and all wait as long.
func (s *Service) nextBatch() (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.batches) == 0 {
		return time.Time{}, false
	}
	return s.batches[0].due, true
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

		ignored := s.inspect(ctx, ask)

		s.mu.Lock()
		for id, ig := range ignored {
			if w := s.containers[id]; w != nil {
				w.checked, w.ignored = true, ig
			}
		}
		updated := s.recordLocked(b, time.Now())
		st := s.stateLocked()
		s.mu.Unlock()
		if updated {
			s.changed(Update{State: st})
		}
	}
}

// inspect asks Docker once about each container and returns which ones to
// ignore: those that are gone, and those the user has in a terminal, started
// with --rm or with -it. A container Docker does not answer for in time is
// left out, and so reported: it did fail.
func (s *Service) inspect(ctx context.Context, ids []string) map[string]bool {
	if s.docker == nil || len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, inspectTimeout)
	defer cancel()
	ignored := make(map[string]bool, len(ids))
	for _, id := range ids {
		res, err := s.docker.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
		if err != nil {
			if errdefs.IsNotFound(err) {
				ignored[id] = true
			}
			continue
		}
		hc, cfg := res.Container.HostConfig, res.Container.Config
		ignored[id] = hc != nil && hc.AutoRemove || cfg != nil && cfg.Tty && cfg.OpenStdin
	}
	return ignored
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
		if w == nil || b.kind == KindFailed && w.ignored {
			continue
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
			s.containers[m.id].entry = e.ID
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
