package notices

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/moby/moby/api/types/events"

	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

const (
	// calmAfter is how long a project must be quiet for its activity to
	// become an entry, and activityCap bounds the wait for one that is not:
	// a slow stop, or a service that waits for another to be healthy.
	calmAfter   = 3 * time.Second
	activityCap = 30 * time.Second
	// ownGrace covers the events of Berth's own work that arrive just after
	// it ended.
	ownGrace = 2 * time.Second
)

// Labels compose names a container by; a recreated one keeps them.
const (
	serviceLabel = "com.docker.compose.service"
	numberLabel  = "com.docker.compose.container-number"
)

// activity gathers what somebody does to one compose project from outside
// Berth, until it calms down.
type activity struct {
	first, last time.Time
	// changes are the containers by service and number, so that a recreated
	// container stays one.
	changes map[string]*change
}

// change is what an activity did to one container: only the difference
// between before and after counts, so a one-shot job that ran and ended, or
// a container started and stopped again, is none.
type change struct {
	id string
	// known says that was holds whether it ran before.
	known, was bool
	up         bool
	// asked says that it was stopped on request, so it was restarted when
	// it is up again.
	asked   bool
	removed bool
	// retry says that the start may be Docker's, by the restart policy.
	retry bool
	// stopping and created, the ID of a container not started yet, say that
	// more is to come.
	stopping bool
	created  string
}

func (c *change) saw(running bool) {
	if !c.known {
		c.known, c.was, c.up = true, running, running
	}
}

func (a *activity) due() time.Time {
	end := a.first.Add(activityCap)
	for _, c := range a.changes {
		if c.stopping || c.created != "" {
			return end
		}
	}
	if calm := a.last.Add(calmAfter); calm.Before(end) {
		return calm
	}
	return end
}

// ownWork is work of Berth that is going, or that ended just before until.
type ownWork struct {
	going int
	until time.Time
}

func containerKey(id string) string { return "container " + id }
func projectKey(name string) string { return "project " + name }

// Acting says that Berth itself is about to start, stop, restart or remove
// these containers: their events are no activity until done is called, and
// a moment longer.
func (s *Service) Acting(containerIDs ...string) (done func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range containerIDs {
		s.beginLocked(containerKey(id))
	}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range containerIDs {
			s.endLocked(containerKey(id))
		}
	}
}

// RunStarted says that a run is about to work on its project; RunEnded ends
// it.
func (s *Service) RunStarted(run scenarios.Run) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.beginLocked(projectKey(run.Project))
}

func (s *Service) beginLocked(key string) {
	now := time.Now()
	for k, o := range s.own {
		if o.going == 0 && now.After(o.until) {
			delete(s.own, k)
		}
	}
	if s.own[key] == nil {
		s.own[key] = &ownWork{}
	}
	s.own[key].going++
}

func (s *Service) endLocked(key string) {
	if o := s.own[key]; o != nil && o.going > 0 {
		o.going--
		o.until = time.Now().Add(ownGrace)
	}
}

func (s *Service) isOwnLocked(id, project string, now time.Time) bool {
	for _, key := range []string{containerKey(id), projectKey(project)} {
		if o := s.own[key]; o != nil && (o.going > 0 || !now.After(o.until)) {
			return true
		}
	}
	return false
}

// trackLocked adds an event of a compose service's container to the activity
// of its project; requested says that a die was asked for. Handle has
// updated what is watched already.
//
// docker compose up sends create for every new container first. To recreate
// one it creates the new container, stops and destroys the old one, and
// starts the new one; it also starts completed one-shot jobs again.
func (s *Service) trackLocked(m events.Message, requested bool, now time.Time) {
	attrs := m.Actor.Attributes
	if !docker.IsReplica(attrs) {
		return
	}
	id, project := m.Actor.ID, docker.ContainerProject(attrs)
	w := s.containers[id]
	own := s.isOwnLocked(id, project, now)
	ended, retry := false, false
	switch m.Action {
	case events.ActionKill:
		if !endsContainer(attrs["signal"]) {
			return
		}
		w.ownStop = own
	case events.ActionStop:
		own = own || w.ownStop
		w.exited = false
	case events.ActionDie:
		own = own || w != nil && w.ownStop
		ended = !requested
		if ended || w != nil {
			s.watchLocked(id).exited = ended
		}
	case events.ActionStart:
		if w != nil {
			retry = w.exited
			w.exited, w.ownStop = false, false
			if retry && w.checked {
				if w.kind.restarts {
					return
				}
				retry = false
			}
		}
	case events.ActionRestart:
		// Comes after the start; a job may have ended even before it.
		if w != nil && w.exited {
			return
		}
	case events.ActionCreate, events.ActionDestroy:
	default:
		return
	}

	slot := attrs[serviceLabel] + "/" + attrs[numberLabel]
	a := s.activities[project]
	if own {
		// Whatever was done to it before is out of date.
		if a != nil {
			delete(a.changes, slot)
			s.poke()
		}
		return
	}
	if ended && (a == nil || a.changes[slot] == nil) {
		return
	}
	if a == nil {
		a = &activity{first: now, last: now, changes: make(map[string]*change)}
		s.activities[project] = a
	}
	c := a.changes[slot]
	if c == nil {
		c = &change{}
		a.changes[slot] = c
	}
	switch m.Action {
	case events.ActionCreate:
		c.created = id
	case events.ActionKill:
		c.saw(true)
		c.stopping = true
	case events.ActionStop, events.ActionDie:
		c.saw(true)
		c.up, c.stopping = false, false
		c.asked = !ended
		if ended {
			c.was = false
		}
	case events.ActionStart, events.ActionRestart:
		c.saw(false)
		c.id, c.up, c.removed, c.retry = id, true, false, retry
		if c.created == id {
			c.created = ""
		}
	case events.ActionDestroy:
		if c.created == id {
			c.created = ""
			break
		}
		c.saw(false)
		c.up, c.stopping, c.removed = false, false, true
	}
	// A restart loop must not hold the report back.
	if !ended && !retry {
		a.last = now
	}
	s.poke()
}

// nextActivityLocked returns the project whose activity is due first.
func (s *Service) nextActivityLocked() (project string, due time.Time, ok bool) {
	for p, a := range s.activities {
		if at := a.due(); !ok || at.Before(due) {
			project, due, ok = p, at, true
		}
	}
	return project, due, ok
}

// reportActivities turns the activities that are due into entries.
func (s *Service) reportActivities(ctx context.Context) {
	for {
		s.mu.Lock()
		project, due, ok := s.nextActivityLocked()
		if !ok || time.Now().Before(due) {
			s.mu.Unlock()
			return
		}
		a := s.activities[project]
		delete(s.activities, project)
		var ask []string
		for _, c := range a.changes {
			if w := s.containers[c.id]; c.retry && c.up && w != nil && !w.checked {
				ask = append(ask, c.id)
			}
		}
		s.mu.Unlock()

		kinds := s.inspect(ctx, ask)

		s.mu.Lock()
		s.learnLocked(kinds)
		text := s.activityTextLocked(project, a)
		if text != "" {
			s.replaceActivityLocked(project, text, time.Now())
		}
		st := s.stateLocked()
		s.mu.Unlock()
		if text != "" {
			s.changed(Update{State: st})
		}
	}
}

// activityTextLocked says what a changed, or "" when nothing did.
func (s *Service) activityTextLocked(project string, a *activity) string {
	var started, restarted, stopped, removed int
	ran := false
	for _, c := range a.changes {
		if c.retry && c.up {
			// Without an answer from Docker it stays quiet too.
			if w := s.containers[c.id]; w == nil || !w.startedByHand() {
				continue
			}
		}
		switch {
		case c.created != "":
			// The new container of this service has not started yet.
		case c.up && !c.was:
			started++
		case c.up && c.asked:
			restarted++
		case !c.up && c.removed:
			removed++
			ran = ran || c.was
		case !c.up && c.was:
			stopped++
		}
	}
	gone := "removed"
	if ran {
		gone = "stopped and removed"
	}
	var parts []string
	for _, p := range []struct {
		n    int
		what string
	}{{started, "started"}, {restarted, "restarted"}, {stopped, "stopped"}, {removed, gone}} {
		switch {
		case p.n == 0:
		case len(parts) > 0:
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.what))
		case p.n == 1:
			parts = append(parts, "1 container "+p.what)
		default:
			parts = append(parts, fmt.Sprintf("%d containers %s", p.n, p.what))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return project + ": " + strings.Join(parts, ", ")
}
