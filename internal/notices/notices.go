// Package notices tells the user what ended or broke while they may have
// been looking elsewhere: a run started in Berth ended, a container failed,
// a container became unhealthy. Each becomes an entry of the Notifications
// panel, and shows as a toast or as a desktop notification depending on
// whether the window has the focus. A compose project that somebody started,
// stopped, restarted or removed outside Berth is an entry too, in the panel
// only.
//
// It reads the container events of the app's one /events subscription and
// has no timer but the short ones that gather events into one entry.
package notices

import (
	"context"
	"errors"
	"log"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/YahorSviarchkou/berth/internal/desktop"
)

const (
	// maxItems is how many entries are kept, in memory only.
	maxItems = 50
	// sendQueue bounds the desktop notifications waiting for a notification
	// daemon that does not answer; more than that are dropped.
	sendQueue = 16
)

// Kind says what a Notice is about.
type Kind string

const (
	// KindRun is a run started in Berth that ended.
	KindRun Kind = "run"
	// KindFailed is one or more containers that failed.
	KindFailed Kind = "failed"
	// KindUnhealthy is one or more containers whose health check fails.
	KindUnhealthy Kind = "unhealthy"
	// KindActivity is a compose project that was started, stopped, restarted
	// or removed outside Berth. A project has only its latest.
	KindActivity Kind = "activity"
	// KindExport is a log exported to a file.
	KindExport Kind = "export"
)

// Notice is one entry of the panel. Its text carries names and exit codes
// only, never output, environment or commands: a desktop notification can
// show it on a lock screen.
type Notice struct {
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`
	// Problem is false only for a run that succeeded, activity and exports.
	Problem bool   `json:"problem"`
	Text    string `json:"text"`
	// At is when it last happened, in Unix milliseconds.
	At int64 `json:"at"`
	// ContainerID is set when the entry is about one container.
	ContainerID string `json:"containerId"`
	// Project is the compose project or Dockerfile app, empty for a
	// standalone container.
	Project string `json:"project"`
	// RunID names the run of a KindRun entry.
	RunID string `json:"runId"`
	// Path is the file of a KindExport entry. It stays in the panel, since
	// such an entry never shows on the desktop.
	Path string `json:"path"`
}

// State is everything the panel shows.
type State struct {
	// Rev grows with every change, so the frontend can tell an answer that
	// a later push overtook.
	Rev uint64 `json:"rev"`
	// Items are the entries, newest first.
	Items []Notice `json:"items"`
	// Unread counts the problems that are new since the panel was opened.
	Unread int `json:"unread"`
	// News says that an entry that is no problem is new since then.
	News bool `json:"news"`
	// Desktop is the switch for desktop notifications, and DesktopSupported
	// whether this system has them.
	Desktop          bool `json:"desktop"`
	DesktopSupported bool `json:"desktopSupported"`
}

// Update is the payload of the notices:changed event.
type Update struct {
	State State `json:"state"`
	// Added is the ID of an entry that is news, empty when the entries only
	// changed.
	Added string `json:"added"`
	// Toast says that the window has the focus, so Added also shows as a
	// toast.
	Toast bool `json:"toast"`
}

// Desktop is the part of desktop.Desktop a Service uses.
type Desktop interface {
	CanNotify() bool
	Notify(n desktop.Notification) error
}

// entry is a Notice with what the Service keeps about it.
type entry struct {
	Notice
	unread bool
	// subject is the ID of its desktop notification: a newer one about the
	// same subject replaces it on screen.
	subject string
	// members are the containers of a KindFailed or KindUnhealthy entry.
	members []member
}

// Service keeps the entries. Handle, Missed and RunEnded take what happens
// and return at once; Run does the waiting, the Docker calls and the
// showing.
type Service struct {
	docker  Inspector
	desktop Desktop
	focused func() bool
	changed func(Update)
	path    string

	// wake tells Run that there is something to do.
	wake chan struct{}

	// saveMu keeps the switch and its file in the same order when it is
	// flipped twice in a row. It is taken before mu.
	saveMu sync.Mutex

	// mu guards everything below. It is never held over a Docker call, a
	// file, a notification or a callback.
	mu         sync.Mutex
	rev        uint64
	nextID     uint64
	items      []*entry
	enabled    bool
	containers map[string]*watched
	batches    []*batch
	// activities are the compose projects somebody is working on, and own
	// is the work of Berth itself, by containerKey and projectKey.
	activities map[string]*activity
	own        map[string]*ownWork
	// added are the IDs of entries Run still has to show, in order, and
	// changes says that it has to push the state for another reason.
	added   []string
	changes bool
}

// New returns a Service. docker may be nil, when there is no Docker to
// watch. focused reports whether the user is looking at the window, and
// changed takes every change; both are called from the goroutine running
// Run. path is the file that remembers the switch, empty for none.
func New(docker Inspector, d Desktop, path string, focused func() bool, changed func(Update)) *Service {
	return &Service{
		docker:     docker,
		desktop:    d,
		focused:    focused,
		changed:    changed,
		path:       path,
		wake:       make(chan struct{}, 1),
		enabled:    loadEnabled(path),
		containers: make(map[string]*watched),
		activities: make(map[string]*activity),
		own:        make(map[string]*ownWork),
	}
}

// Run reports what Handle and RunEnded took until ctx is cancelled. What is
// still waiting then is dropped.
func (s *Service) Run(ctx context.Context) {
	send := make(chan desktop.Notification, sendQueue)
	go s.sendDesktop(ctx, send)
	for {
		var due <-chan time.Time
		var timer *time.Timer
		if at, ok := s.nextDue(); ok {
			timer = time.NewTimer(time.Until(at))
			due = timer.C
		}
		select {
		case <-ctx.Done():
		case <-s.wake:
		case <-due:
		}
		if timer != nil {
			timer.Stop()
		}
		if ctx.Err() != nil {
			return
		}
		s.reportBatches(ctx)
		s.reportActivities(ctx)
		s.show(send)
	}
}

// sendDesktop shows desktop notifications one at a time and in order. It
// has its own goroutine, so a notification daemon that hangs does not hold
// up the panel.
func (s *Service) sendDesktop(ctx context.Context, send <-chan desktop.Notification) {
	for {
		select {
		case <-ctx.Done():
			return
		case n := <-send:
			err := s.desktop.Notify(n)
			switch {
			case err == nil:
				log.Printf("notification %s: sent", n.ID)
			case !errors.Is(err, desktop.ErrUnsupported):
				log.Printf("notification %s: %v", n.ID, err)
			}
		}
	}
}

// Exported records that the log of name, a container or a project, was
// written to path. The user just asked for it and the page confirms it, so
// it is no news: the entry is there to find the file again.
func (s *Service) Exported(name, path string) {
	s.mu.Lock()
	s.addLocked(&entry{Notice: Notice{Kind: KindExport, Text: name + ": logs exported", Path: path}}, time.Now(), true)
	s.changes = true
	s.mu.Unlock()
	s.poke()
}

// show pushes the entries added since the last call: with the focus on the
// window as a toast, else as a desktop notification when they are on.
func (s *Service) show(send chan<- desktop.Notification) {
	s.mu.Lock()
	added := s.added
	s.added = nil
	changes := s.changes
	s.changes = false
	st := s.stateLocked()
	s.mu.Unlock()
	if changes {
		s.changed(Update{State: st})
	}

	for _, id := range added {
		focused := s.focused()

		s.mu.Lock()
		i := s.indexOf(id)
		if i < 0 {
			// Cleared before it was shown.
			s.mu.Unlock()
			continue
		}
		e := s.items[i]
		n := desktop.Notification{ID: e.subject, Title: e.Text, Body: memberNames(e.members)}
		u := Update{State: s.stateLocked(), Added: id, Toast: focused}
		s.mu.Unlock()

		s.changed(u)
		// The log says why there was none: from outside, a notification that
		// Berth did not send looks like one the desktop did not show.
		switch {
		case !u.State.DesktopSupported:
			continue
		case focused:
			log.Printf("notification %s: not sent, the window has the focus", n.ID)
			continue
		case !u.State.Desktop:
			log.Printf("notification %s: not sent, desktop notifications are switched off", n.ID)
			continue
		}
		select {
		case send <- n:
		default:
			log.Printf("notification %s: not sent, the desktop does not answer", n.ID)
		}
	}
}

func (s *Service) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// State returns what the panel shows, for a page that loads later than the
// events came.
func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stateLocked()
}

func (s *Service) stateLocked() State {
	st := State{
		Rev:              s.rev,
		Items:            make([]Notice, len(s.items)),
		Desktop:          s.enabled,
		DesktopSupported: s.desktop.CanNotify(),
	}
	for i, e := range s.items {
		st.Items[i] = e.Notice
		switch {
		case !e.unread:
		case e.Problem:
			st.Unread++
		default:
			st.News = true
		}
	}
	return st
}

// Seen clears the unread count and the news: the user opened the panel.
func (s *Service) Seen() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.items {
		e.unread = false
	}
	s.rev++
	return s.stateLocked()
}

// Clear removes every entry.
func (s *Service) Clear() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = nil
	s.rev++
	return s.stateLocked()
}

// SetDesktop turns desktop notifications on or off and remembers it. The
// switch holds until Berth quits even when it could not be saved.
func (s *Service) SetDesktop(on bool) error {
	s.saveMu.Lock()
	defer s.saveMu.Unlock()

	s.mu.Lock()
	s.enabled = on
	s.rev++
	s.mu.Unlock()
	return saveEnabled(s.path, on)
}

// Subject returns the ID of the newest entry the desktop notification id is
// about, or "" when it is gone.
func (s *Service) Subject(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.items {
		if e.subject == id {
			return e.ID
		}
	}
	return ""
}

func (s *Service) indexOf(id string) int {
	return slices.IndexFunc(s.items, func(e *entry) bool { return e.ID == id })
}

// addLocked puts e on top as a new entry. A quiet one is no news: it does
// not count as unread and is not shown outside the panel.
func (s *Service) addLocked(e *entry, now time.Time, quiet bool) {
	s.nextID++
	e.ID = strconv.FormatUint(s.nextID, 10)
	e.At = now.UnixMilli()
	e.unread = !quiet
	s.items = slices.Insert(s.items, 0, e)
	if len(s.items) > maxItems {
		s.items = slices.Delete(s.items, maxItems, len(s.items))
	}
	s.rev++
	if !quiet {
		s.added = append(s.added, e.ID)
	}
}

// replaceActivityLocked puts the activity of project on top, in place of its
// older one. It is new in the panel, but nothing shows outside it.
func (s *Service) replaceActivityLocked(project, text string, now time.Time) {
	s.items = slices.DeleteFunc(s.items, func(e *entry) bool {
		return e.Kind == KindActivity && e.Project == project
	})
	e := &entry{Notice: Notice{Kind: KindActivity, Project: project, Text: text}}
	s.addLocked(e, now, true)
	e.unread = true
}
