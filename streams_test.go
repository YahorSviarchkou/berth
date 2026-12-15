package main

import (
	"context"
	"testing"
	"time"
)

// blocking returns a run function that reports its start on started and
// its end on ended, and returns only when its context ends.
func blocking(started, ended chan<- string, label string) func(ctx context.Context) {
	return func(ctx context.Context) {
		started <- label
		<-ctx.Done()
		ended <- label
	}
}

func receive(t *testing.T, ch <-chan string, want string) {
	t.Helper()
	select {
	case got := <-ch:
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %q", want)
	}
}

func nothing(t *testing.T, ch <-chan string) {
	t.Helper()
	select {
	case got := <-ch:
		t.Fatalf("unexpected %q", got)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestStreamsStartAndStop(t *testing.T) {
	s := newStreams(context.Background())
	started, ended := make(chan string, 4), make(chan string, 4)

	s.start(streamLogs, blocking(started, ended, "a"))
	receive(t, started, "a")
	if !s.active(streamLogs) {
		t.Fatal("stream not active after start")
	}

	s.stop(streamLogs)
	receive(t, ended, "a")
	if s.active(streamLogs) {
		t.Fatal("stream still active after stop")
	}
	s.stop(streamLogs) // stopping a stopped stream is a no-op
	s.wait()
}

func TestStreamsStartReplaces(t *testing.T) {
	s := newStreams(context.Background())
	started, ended := make(chan string, 4), make(chan string, 4)

	s.start(streamLogs, blocking(started, ended, "a"))
	receive(t, started, "a")
	s.start(streamLogs, blocking(started, ended, "b"))
	receive(t, ended, "a")
	receive(t, started, "b")

	// The replaced stream ends after its successor started; the successor
	// must stay registered.
	time.Sleep(20 * time.Millisecond)
	if !s.active(streamLogs) {
		t.Fatal("replacement stream not active")
	}
	nothing(t, ended)

	s.stop(streamLogs)
	receive(t, ended, "b")
	s.wait()
}

func TestStreamsNamesAreIndependent(t *testing.T) {
	s := newStreams(context.Background())
	started, ended := make(chan string, 4), make(chan string, 4)

	s.start(streamLogs, blocking(started, ended, "logs"))
	s.start(streamContainerStats, blocking(started, ended, "stats"))
	<-started
	<-started

	s.stop(streamContainerStats)
	receive(t, ended, "stats")
	nothing(t, ended)
	if !s.active(streamLogs) {
		t.Fatal("stopping one name stopped another")
	}
	s.stopAll()
	receive(t, ended, "logs")
	s.wait()
}

func TestStreamsStopAll(t *testing.T) {
	s := newStreams(context.Background())
	started, ended := make(chan string, 4), make(chan string, 4)

	for _, name := range []string{streamListStats, streamContainerStats, streamLogs} {
		s.start(name, blocking(started, ended, name))
		receive(t, started, name)
	}
	s.stopAll()
	s.wait()
	if len(ended) != 3 {
		t.Fatalf("%d streams ended, want 3", len(ended))
	}
	for _, name := range []string{streamListStats, streamContainerStats, streamLogs} {
		if s.active(name) {
			t.Errorf("%s still active", name)
		}
	}
}

func TestStreamsEndWithParent(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	s := newStreams(parent)
	started, ended := make(chan string, 4), make(chan string, 4)

	s.start(streamLogs, blocking(started, ended, "a"))
	receive(t, started, "a")
	cancel()
	receive(t, ended, "a")
	s.wait()
	if s.active(streamLogs) {
		t.Fatal("stream still active after the parent ended")
	}
}

func TestStreamsRunThatReturnsIsRemoved(t *testing.T) {
	s := newStreams(context.Background())
	s.start(streamLogs, func(context.Context) {})
	s.wait()
	if s.active(streamLogs) {
		t.Fatal("finished stream still active")
	}
}
