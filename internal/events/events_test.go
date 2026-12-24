package events

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

const waitTimeout = 2 * time.Second

// fakeSub is one subscription the fake source hands out.
type fakeSub struct {
	msgs chan events.Message
	errs chan error
}

func newSub() fakeSub {
	return fakeSub{msgs: make(chan events.Message), errs: make(chan error, 1)}
}

// fakeSource hands out the subscriptions the test sends on subs, one per
// Events call, and records the options of every call.
type fakeSource struct {
	subs chan fakeSub
	opts chan client.EventsListOptions
}

func newFakeSource() *fakeSource {
	return &fakeSource{subs: make(chan fakeSub), opts: make(chan client.EventsListOptions, 16)}
}

func (f *fakeSource) Events(ctx context.Context, options client.EventsListOptions) client.EventsResult {
	f.opts <- options
	select {
	case s := <-f.subs:
		return client.EventsResult{Messages: s.msgs, Err: s.errs}
	case <-ctx.Done():
		errs := make(chan error, 1)
		errs <- ctx.Err()
		return client.EventsResult{Messages: make(chan events.Message), Err: errs}
	}
}

type stateCall struct {
	connected bool
	err       error
}

type harness struct {
	src     *fakeSource
	changes chan Change
	states  chan stateCall
	stale   chan string
	seen    chan events.Action
	cancel  context.CancelFunc
	done    chan struct{}
}

// start runs a Hub with short timings; confirmAfter decides how soon a quiet
// subscription counts as connected.
func start(t *testing.T, window, confirmAfter time.Duration) *harness {
	t.Helper()
	h := &harness{
		src:     newFakeSource(),
		changes: make(chan Change, 64),
		states:  make(chan stateCall, 64),
		stale:   make(chan string, 64),
		seen:    make(chan events.Action, 64),
		done:    make(chan struct{}),
	}
	hub := NewHub(h.src, window,
		func(c Change) { h.changes <- c },
		func(connected bool, err error) { h.states <- stateCall{connected, err} })
	hub.backoffBase = time.Millisecond
	hub.backoffMax = 4 * time.Millisecond
	hub.confirmAfter = confirmAfter
	hub.Invalidate = func(id string) { h.stale <- id }
	hub.Observe = func(m events.Message) { h.seen <- m.Action }

	ctx, cancel := context.WithCancel(context.Background())
	h.cancel = cancel
	go func() {
		hub.Run(ctx)
		close(h.done)
	}()
	t.Cleanup(func() {
		cancel()
		<-h.done
	})
	return h
}

func (h *harness) connect(t *testing.T) fakeSub {
	t.Helper()
	s := newSub()
	select {
	case h.src.subs <- s:
	case <-time.After(waitTimeout):
		t.Fatal("Hub did not subscribe")
	}
	return s
}

func send(t *testing.T, s fakeSub, types ...events.Type) {
	t.Helper()
	for _, typ := range types {
		select {
		case s.msgs <- events.Message{Type: typ}:
		case <-time.After(waitTimeout):
			t.Fatal("Hub did not read the event")
		}
	}
}

func (h *harness) nextChange(t *testing.T) Change {
	t.Helper()
	select {
	case c := <-h.changes:
		return c
	case <-time.After(waitTimeout):
		t.Fatal("no change emitted")
		return Change{}
	}
}

func (h *harness) nextState(t *testing.T) stateCall {
	t.Helper()
	select {
	case s := <-h.states:
		return s
	case <-time.After(waitTimeout):
		t.Fatal("no state reported")
		return stateCall{}
	}
}

// noChange waits a few windows to make sure nothing more is emitted.
func (h *harness) noChange(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case c := <-h.changes:
		t.Fatalf("unexpected change %+v", c)
	case <-time.After(d):
	}
}

func TestHubSubscribesToListTypes(t *testing.T) {
	h := start(t, 10*time.Millisecond, time.Hour)
	opts := <-h.src.opts
	want := map[string]bool{"container": true, "image": true, "volume": true, "builder": true}
	got := opts.Filters["type"]
	if len(got) != len(want) {
		t.Fatalf("type filter = %v, want %v", got, want)
	}
	for k := range want {
		if !got[k] {
			t.Fatalf("type filter = %v, want %v", got, want)
		}
	}
}

func TestHubBatchesEventsInOneWindow(t *testing.T) {
	h := start(t, 50*time.Millisecond, time.Hour)
	s := h.connect(t)
	for range 30 {
		send(t, s, events.ContainerEventType)
	}
	if got, want := h.nextChange(t), (Change{Containers: true}); got != want {
		t.Fatalf("change = %+v, want %+v", got, want)
	}
	h.noChange(t, 100*time.Millisecond)
}

func TestHubMapsEventTypes(t *testing.T) {
	tests := []struct {
		name  string
		types []events.Type
		want  Change
	}{
		{"container", []events.Type{events.ContainerEventType}, Change{Containers: true}},
		{"image", []events.Type{events.ImageEventType}, Change{Images: true}},
		{"volume", []events.Type{events.VolumeEventType}, Change{Volumes: true}},
		{"builder", []events.Type{events.BuilderEventType}, Change{BuildCache: true}},
		{"all merged", []events.Type{events.BuilderEventType, events.VolumeEventType, events.ImageEventType, events.ContainerEventType}, Change{Containers: true, Images: true, Volumes: true, BuildCache: true}},
		{"other types ignored", []events.Type{events.NetworkEventType, events.ImageEventType}, Change{Images: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := start(t, 30*time.Millisecond, time.Hour)
			s := h.connect(t)
			send(t, s, tt.types...)
			if got := h.nextChange(t); got != tt.want {
				t.Fatalf("change = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestChangeFor(t *testing.T) {
	tests := []struct {
		typ    events.Type
		action events.Action
		want   Change
	}{
		{events.ContainerEventType, events.ActionStart, Change{Containers: true}},
		{events.ContainerEventType, events.ActionDie, Change{Containers: true}},
		{events.ContainerEventType, events.ActionCreate, Change{Containers: true, Volumes: true}},
		{events.ContainerEventType, events.ActionDestroy, Change{Containers: true, Volumes: true}},
		{events.ContainerEventType, events.ActionRemove, Change{Containers: true}},
		{events.ContainerEventType, "health_status: healthy", Change{Containers: true}},
		{events.ContainerEventType, events.ActionExecCreate, Change{}},
		{events.ContainerEventType, events.ActionExecStart, Change{}},
		{events.ContainerEventType, events.ActionExecDie, Change{}},
		{events.ContainerEventType, "exec_start: sh -c echo hi", Change{}},
		{events.ContainerEventType, "exec_create: /bin/true", Change{}},
		{events.ImageEventType, events.ActionPull, Change{Images: true}},
		{events.VolumeEventType, events.ActionCreate, Change{Volumes: true}},
		{events.BuilderEventType, events.ActionPrune, Change{BuildCache: true}},
		{events.NetworkEventType, events.ActionConnect, Change{}},
	}
	for _, tt := range tests {
		if got := changeFor(events.Message{Type: tt.typ, Action: tt.action}); got != tt.want {
			t.Errorf("changeFor(%s %q) = %+v, want %+v", tt.typ, tt.action, got, tt.want)
		}
	}
}

func TestHubIgnoresExecEvents(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	for _, a := range []events.Action{events.ActionExecCreate, "exec_start: sh -c true", events.ActionExecDie} {
		select {
		case s.msgs <- events.Message{Type: events.ContainerEventType, Action: a}:
		case <-time.After(waitTimeout):
			t.Fatal("Hub did not read the event")
		}
	}
	h.noChange(t, 50*time.Millisecond)
}

func TestHubObservesContainers(t *testing.T) {
	h := start(t, time.Hour, time.Hour)
	s := h.connect(t)
	for _, m := range []events.Message{
		{Type: events.ContainerEventType, Action: events.ActionKill},
		{Type: events.ImageEventType, Action: events.ActionPull},
		{Type: events.ContainerEventType, Action: events.ActionDie},
	} {
		select {
		case s.msgs <- m:
		case <-time.After(waitTimeout):
			t.Fatal("Hub did not read the event")
		}
	}
	for _, want := range []events.Action{events.ActionKill, events.ActionDie} {
		select {
		case got := <-h.seen:
			if got != want {
				t.Fatalf("observed %q, want %q", got, want)
			}
		case <-time.After(waitTimeout):
			t.Fatalf("%q was not observed", want)
		}
	}
}

func TestHubInvalidatesContainers(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	for _, m := range []events.Message{
		{Type: events.ContainerEventType, Action: events.ActionStart, Actor: events.Actor{ID: "started"}},
		{Type: events.ContainerEventType, Action: events.ActionUpdate, Actor: events.Actor{ID: "updated"}},
		{Type: events.VolumeEventType, Action: events.ActionDestroy, Actor: events.Actor{ID: "volume"}},
		{Type: events.ContainerEventType, Action: events.ActionUpdate},
		{Type: events.ContainerEventType, Action: events.ActionDestroy, Actor: events.Actor{ID: "gone"}},
	} {
		select {
		case s.msgs <- m:
		case <-time.After(waitTimeout):
			t.Fatal("Hub did not read the event")
		}
	}
	h.wantStale(t, "updated", "gone")

	// Events may have been missed while the stream was down.
	s.errs <- errors.New("daemon down")
	send(t, h.connect(t), events.ImageEventType)
	h.wantStale(t, "")
}

// wantStale reads the invalidated IDs and checks that no more came.
func (h *harness) wantStale(t *testing.T, want ...string) {
	t.Helper()
	for _, id := range want {
		select {
		case got := <-h.stale:
			if got != id {
				t.Fatalf("invalidated %q, want %q", got, id)
			}
		case <-time.After(waitTimeout):
			t.Fatalf("%q was not invalidated", id)
		}
	}
	select {
	case got := <-h.stale:
		t.Fatalf("unexpectedly invalidated %q", got)
	case <-time.After(20 * time.Millisecond):
	}
}

func TestHubNeverEmitsEmptyChange(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	send(t, s, events.NetworkEventType, events.DaemonEventType)
	h.noChange(t, 50*time.Millisecond)
}

func TestHubSeparateWindows(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	send(t, s, events.ContainerEventType)
	if got := h.nextChange(t); got != (Change{Containers: true}) {
		t.Fatalf("first change = %+v", got)
	}
	send(t, s, events.ImageEventType)
	if got := h.nextChange(t); got != (Change{Images: true}) {
		t.Fatalf("second change = %+v", got)
	}
}

func TestHubReportsConnectedOnFirstMessage(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	send(t, s, events.ContainerEventType, events.ContainerEventType)
	if got := h.nextState(t); got != (stateCall{connected: true}) {
		t.Fatalf("state = %+v, want connected", got)
	}
	h.nextChange(t)
	select {
	case st := <-h.states:
		t.Fatalf("state reported twice: %+v", st)
	default:
	}
}

func TestHubReportsConnectedAfterQuietSubscription(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Millisecond)
	h.connect(t)
	if got := h.nextState(t); got != (stateCall{connected: true}) {
		t.Fatalf("state = %+v, want connected", got)
	}
}

func TestHubReconnectsAndResyncs(t *testing.T) {
	errDown := errors.New("daemon down")
	h := start(t, 5*time.Millisecond, time.Hour)

	first := h.connect(t)
	send(t, first, events.ContainerEventType)
	if got := h.nextState(t); !got.connected {
		t.Fatalf("state = %+v, want connected", got)
	}
	if got := h.nextChange(t); got.Resync {
		t.Fatalf("first connection must not resync: %+v", got)
	}

	first.errs <- errDown
	if got := h.nextState(t); got.connected || !errors.Is(got.err, errDown) {
		t.Fatalf("state = %+v, want disconnected with %v", got, errDown)
	}

	// A failed attempt in between reports the error again and no Resync.
	failed := h.connect(t)
	failed.errs <- errDown
	if got := h.nextState(t); got.connected || !errors.Is(got.err, errDown) {
		t.Fatalf("state = %+v, want disconnected with %v", got, errDown)
	}

	second := h.connect(t)
	send(t, second, events.ContainerEventType)
	if got := h.nextState(t); !got.connected {
		t.Fatalf("state = %+v, want connected", got)
	}
	want := Change{Containers: true, Images: true, Volumes: true, Resync: true}
	if got := h.nextChange(t); got != want {
		t.Fatalf("change = %+v, want %+v", got, want)
	}
	h.noChange(t, 30*time.Millisecond)
}

func TestHubResubscribesWhenStreamCloses(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	close(s.errs)
	if got := h.nextState(t); got.connected || got.err == nil {
		t.Fatalf("state = %+v, want disconnected with an error", got)
	}
	h.connect(t)
}

func TestHubStopsOnCancel(t *testing.T) {
	h := start(t, time.Hour, time.Hour)
	s := h.connect(t)
	send(t, s, events.ContainerEventType)
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return after cancel")
	}
	select {
	case c := <-h.changes:
		t.Fatalf("pending change emitted after cancel: %+v", c)
	default:
	}
}

func TestHubStopsOnCancelDuringBackoff(t *testing.T) {
	h := start(t, 5*time.Millisecond, time.Hour)
	s := h.connect(t)
	s.errs <- errors.New("daemon down")
	h.nextState(t)
	h.cancel()
	select {
	case <-h.done:
	case <-time.After(waitTimeout):
		t.Fatal("Run did not return after cancel")
	}
}
