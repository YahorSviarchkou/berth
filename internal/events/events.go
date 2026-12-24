// Package events keeps one /events subscription for the whole app and turns
// bursts of Docker events into batched change notifications.
package events

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

// Change tells the frontend which lists to reload. Resync means everything
// must be reloaded, after a reconnect.
type Change struct {
	Containers bool `json:"containers"`
	Images     bool `json:"images"`
	Volumes    bool `json:"volumes"`
	BuildCache bool `json:"buildCache"`
	Resync     bool `json:"resync"`
}

func (c Change) empty() bool {
	return !c.Containers && !c.Images && !c.Volumes && !c.BuildCache && !c.Resync
}

func (c Change) merge(o Change) Change {
	return Change{
		Containers: c.Containers || o.Containers,
		Images:     c.Images || o.Images,
		Volumes:    c.Volumes || o.Volumes,
		BuildCache: c.BuildCache || o.BuildCache,
		Resync:     c.Resync || o.Resync,
	}
}

// changeFor maps an event to the list it affects; other types give an empty
// Change.
func changeFor(m events.Message) Change {
	switch m.Type {
	case events.ContainerEventType:
		// Exec events (healthchecks, `docker exec`) change no list. Their
		// action may carry the command: "exec_start: sh -c ...".
		if strings.HasPrefix(string(m.Action), "exec_") {
			return Change{}
		}
		// A container that appears or goes away changes the "Used by" of
		// the volumes it mounts; the Engine sends no volume event for that.
		if m.Action == events.ActionCreate || m.Action == events.ActionDestroy {
			return Change{Containers: true, Volumes: true}
		}
		return Change{Containers: true}
	case events.ImageEventType:
		return Change{Images: true}
	case events.VolumeEventType:
		return Change{Volumes: true}
	case events.BuilderEventType:
		// Only a clean-up sends one; a build ends with an image event, or
		// with none when it failed or was asked for no image.
		return Change{BuildCache: true}
	}
	return Change{}
}

// outdatesInspect reports whether m names a container whose configuration
// changed or that is gone.
func outdatesInspect(m events.Message) bool {
	return m.Type == events.ContainerEventType && m.Actor.ID != "" &&
		(m.Action == events.ActionUpdate || m.Action == events.ActionDestroy)
}

// Source is the event stream of the Docker client; tests pass a fake.
type Source interface {
	Events(ctx context.Context, options client.EventsListOptions) client.EventsResult
}

var _ Source = (*client.Client)(nil)

const (
	defaultBackoffBase  = time.Second
	defaultBackoffMax   = 10 * time.Second
	defaultConfirmAfter = 250 * time.Millisecond
)

var errStreamClosed = errors.New("docker event stream closed")

// Hub subscribes to Docker events, merges the ones that arrive within a
// window into one Change, and reconnects when the stream breaks.
type Hub struct {
	src    Source
	window time.Duration
	emit   func(Change)
	state  func(connected bool, err error)

	// Invalidate, when set before Run, gets the ID of a container that
	// docker update changed or that was removed, as the event arrives:
	// anything cached from its inspect is out of date. After a reconnect it
	// gets an empty ID, for every container, since events were missed. It is
	// called from the goroutine running Run.
	Invalidate func(containerID string)

	// Observe, when set before Run, gets every container event as it arrives,
	// unbatched, after a possible Invalidate. It must not block. It is called
	// from the goroutine running Run.
	Observe func(events.Message)

	// Unexported so tests can shorten them without widening NewHub.
	backoffBase time.Duration
	backoffMax  time.Duration
	// confirmAfter is how long a subscription must stay without an error to
	// count as connected when no event arrives: the client reports a failed
	// request on the error channel only after Events has returned.
	confirmAfter time.Duration
}

// NewHub returns a Hub that reads from src, emits one Change per window, and
// reports connection changes to state. Both emit and state are required and
// are called from the goroutine running Run.
func NewHub(src Source, window time.Duration, emit func(Change), state func(connected bool, err error)) *Hub {
	return &Hub{
		src:          src,
		window:       window,
		emit:         emit,
		state:        state,
		backoffBase:  defaultBackoffBase,
		backoffMax:   defaultBackoffMax,
		confirmAfter: defaultConfirmAfter,
	}
}

// Run subscribes and emits changes until ctx is cancelled. When the stream
// breaks it reports state(false, err), waits with an exponential backoff and
// subscribes again; every connection after a failure is reported with
// state(true, nil) and followed by one Change with Resync set. Changes still
// pending when ctx is cancelled are dropped.
func (h *Hub) Run(ctx context.Context) {
	b := batch{window: h.window, emit: h.emit}
	defer b.stop()

	delay := h.backoffBase
	first := true
	for {
		connected, err := h.subscribe(ctx, &b, !first)
		if ctx.Err() != nil {
			return
		}
		first = false
		if connected {
			delay = h.backoffBase
		}
		h.state(false, err)

		wait := time.NewTimer(delay)
		if !b.waitFor(ctx, wait.C) {
			wait.Stop()
			return
		}
		delay = min(delay*2, h.backoffMax)
	}
}

// subscribe reads one subscription until it fails or ctx is done. It returns
// whether it was confirmed as connected and the error that ended it.
func (h *Hub) subscribe(ctx context.Context, b *batch, resync bool) (bool, error) {
	subCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	res := h.src.Events(subCtx, client.EventsListOptions{
		Filters: make(client.Filters).Add("type",
			string(events.ContainerEventType),
			string(events.ImageEventType),
			string(events.VolumeEventType),
			string(events.BuilderEventType)),
	})

	confirm := time.NewTimer(h.confirmAfter)
	defer confirm.Stop()
	confirmC := confirm.C
	connected := false
	markConnected := func() {
		if connected {
			return
		}
		connected = true
		confirmC = nil
		h.state(true, nil)
		if resync {
			h.invalidate("")
			b.add(Change{Containers: true, Images: true, Volumes: true, Resync: true})
		}
	}

	for {
		select {
		case <-ctx.Done():
			return connected, ctx.Err()
		case m, ok := <-res.Messages:
			if !ok {
				return connected, errStreamClosed
			}
			markConnected()
			if outdatesInspect(m) {
				h.invalidate(m.Actor.ID)
			}
			if h.Observe != nil && m.Type == events.ContainerEventType {
				h.Observe(m)
			}
			b.add(changeFor(m))
		case err, ok := <-res.Err:
			if !ok || err == nil {
				err = errStreamClosed
			}
			return connected, err
		case <-confirmC:
			markConnected()
		case <-b.timerC:
			b.flush()
		}
	}
}

func (h *Hub) invalidate(containerID string) {
	if h.Invalidate != nil {
		h.Invalidate(containerID)
	}
}

// batch merges changes that arrive within window and emits them once when
// the window ends. The window opens with the first change after a quiet
// period, so an idle Hub runs no timer.
type batch struct {
	window  time.Duration
	emit    func(Change)
	pending Change
	timer   *time.Timer
	timerC  <-chan time.Time
}

func (b *batch) add(c Change) {
	if c.empty() {
		return
	}
	b.pending = b.pending.merge(c)
	if b.timer == nil {
		b.timer = time.NewTimer(b.window)
		b.timerC = b.timer.C
	}
}

func (b *batch) flush() {
	b.timer, b.timerC = nil, nil
	if b.pending.empty() {
		return
	}
	c := b.pending
	b.pending = Change{}
	b.emit(c)
}

func (b *batch) stop() {
	if b.timer != nil {
		b.timer.Stop()
	}
}

// waitFor flushes windows that end while waiting for c; it returns false
// when ctx is done first.
func (b *batch) waitFor(ctx context.Context, c <-chan time.Time) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-c:
			return true
		case <-b.timerC:
			b.flush()
		}
	}
}
