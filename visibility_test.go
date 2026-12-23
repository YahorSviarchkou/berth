package main

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/events"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

type emitted struct {
	name string
	data any
}

type recorder struct {
	mu     sync.Mutex
	events []emitted
}

func (r *recorder) emit(name string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, emitted{name, data})
}

func (r *recorder) take() []emitted {
	r.mu.Lock()
	defer r.mu.Unlock()
	got := r.events
	r.events = nil
	return got
}

func TestSetVisible(t *testing.T) {
	a := NewApp(nil, errors.New("no docker"), nil, scenarios.NewStore(""), "")
	rec := &recorder{}
	a.attach(rec.emit, func(string) {})

	ended := make(chan string, 3)
	for _, name := range []string{streamListStats, streamContainerStats, streamLogs} {
		a.streams.start(name, "", func(ctx context.Context, _ uint64) {
			<-ctx.Done()
			ended <- name
		})
	}

	a.setVisible(true) // already visible: nothing happens
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("visible again emitted %v", got)
	}

	a.setVisible(false)
	a.streams.wait()
	if len(ended) != 3 {
		t.Fatalf("%d streams stopped on hide, want 3", len(ended))
	}
	if got, want := rec.take(), []emitted{{eventVisibility, false}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("hide emitted %v, want %v", got, want)
	}

	a.setVisible(false) // minimise after hide
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("second hide emitted %v", got)
	}

	a.setVisible(true)
	want := []emitted{
		{eventVisibility, true},
		{eventDockerChanged, events.Change{Containers: true, Images: true, Volumes: true, Resync: true}},
	}
	if got := rec.take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("show emitted %v, want %v", got, want)
	}
}

func TestStreamEnded(t *testing.T) {
	a := NewApp(nil, errors.New("no docker"), nil, scenarios.NewStore(""), "")
	rec := &recorder{}
	a.attach(rec.emit, func(string) {})

	live := context.Background()
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	errGone := errors.New("no such container: abc")

	a.streamEnded(stopped, streamKindLogs, "abc", 3, nil)
	a.streamEnded(stopped, streamKindLogs, "abc", 3, errGone)
	a.streamEnded(live, streamKindStats, "abc", 0, nil)
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("cancellation or the end of stats emitted %v", got)
	}

	a.streamEnded(live, streamKindStats, "abc", 0, errGone)
	a.streamEnded(live, streamKindLogs, "abc", 3, errGone)
	a.streamEnded(live, streamKindLogs, "abc", 4, nil)
	want := []emitted{
		{eventStreamError, StreamError{Kind: "stats", ContainerID: "abc", Error: "no such container: abc"}},
		{eventStreamError, StreamError{Kind: "logs", ContainerID: "abc", Gen: 3, Error: "no such container: abc"}},
		{eventStreamEnded, StreamEnded{Kind: "logs", ContainerID: "abc", Gen: 4}},
	}
	if got := rec.take(); !reflect.DeepEqual(got, want) {
		t.Fatalf("emitted %v, want %v", got, want)
	}
}

type fakeWindow struct{ visible, minimised bool }

func (w fakeWindow) IsVisible() bool   { return w.visible }
func (w fakeWindow) IsMinimised() bool { return w.minimised }

func TestApplyIfCurrent(t *testing.T) {
	tests := []struct {
		name    string
		w       fakeWindow
		visible bool
		want    []bool
	}{
		{"late hide after show", fakeWindow{visible: true}, false, nil},
		{"hide", fakeWindow{}, false, []bool{false}},
		{"minimise", fakeWindow{visible: true, minimised: true}, false, []bool{false}},
		{"show", fakeWindow{visible: true}, true, []bool{true}},
		{"late show after hide", fakeWindow{}, true, nil},
		{"restore while minimised", fakeWindow{visible: true, minimised: true}, true, nil},
	}
	for _, tt := range tests {
		var got []bool
		applyIfCurrent(tt.w, tt.visible, func(v bool) { got = append(got, v) })
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: set %v, want %v", tt.name, got, tt.want)
		}
	}
}
