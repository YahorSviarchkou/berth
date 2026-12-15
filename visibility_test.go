package main

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/events"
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
	a := NewApp(nil, errors.New("no docker"), nil)
	rec := &recorder{}
	a.attach(rec.emit, func(string) {})

	ended := make(chan string, 3)
	for _, name := range []string{streamListStats, streamContainerStats, streamLogs} {
		a.streams.start(name, func(ctx context.Context) {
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
