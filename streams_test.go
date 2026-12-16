package main

import (
	"context"
	"sync"
	"testing"
	"time"
)

// blocking returns a run function that reports its start on started and
// its end on ended, and returns only when its context ends.
func blocking(started, ended chan<- string, label string) func(ctx context.Context, gen uint64) {
	return func(ctx context.Context, _ uint64) {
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

	s.start(streamLogs, "", blocking(started, ended, "a"))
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

	s.start(streamLogs, "", blocking(started, ended, "a"))
	receive(t, started, "a")
	s.start(streamLogs, "", blocking(started, ended, "b"))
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

	s.start(streamLogs, "", blocking(started, ended, "logs"))
	s.start(streamContainerStats, "", blocking(started, ended, "stats"))
	<-started
	<-started

	s.stop(streamContainerStats)
	receive(t, ended, "stats")
	nothing(t, ended)
	if !s.active(streamLogs) {
		t.Fatal("stopping one name stopped another")
	}
	s.pause()
	receive(t, ended, "logs")
	s.wait()
}

func TestStreamsPause(t *testing.T) {
	s := newStreams(context.Background())
	started, ended := make(chan string, 4), make(chan string, 4)

	for _, name := range []string{streamListStats, streamContainerStats, streamLogs} {
		s.start(name, "", blocking(started, ended, name))
		receive(t, started, name)
	}
	s.pause()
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

	s.start(streamLogs, "", blocking(started, ended, "a"))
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
	s.start(streamLogs, "", func(context.Context, uint64) {})
	s.wait()
	if s.active(streamLogs) {
		t.Fatal("finished stream still active")
	}
}

func TestStreamsStaleStopKeepsNewerStream(t *testing.T) {
	s := newStreams(context.Background())
	started, ended := make(chan string, 4), make(chan string, 4)

	oldGen, _ := s.start(streamLogs, "a", blocking(started, ended, "old"))
	receive(t, started, "old")
	newGen, _ := s.start(streamLogs, "b", blocking(started, ended, "new"))
	receive(t, ended, "old")
	receive(t, started, "new")
	if newGen <= oldGen {
		t.Fatalf("generations %d then %d, want increasing", oldGen, newGen)
	}

	// The screen of the old stream went away after the new one started.
	s.stopGen(streamLogs, oldGen)
	s.stopID(streamLogs, "a")
	nothing(t, ended)
	if s.current(streamLogs) != newGen {
		t.Fatal("a stale stop cancelled the newer stream")
	}

	s.stopID(streamLogs, "b")
	receive(t, ended, "new")
	newer, _ := s.start(streamLogs, "b", blocking(started, ended, "newer"))
	receive(t, started, "newer")
	s.stopGen(streamLogs, newer)
	receive(t, ended, "newer")
	s.wait()
}

func TestStreamsConcurrentStartsKeepNewestGen(t *testing.T) {
	for range 50 {
		s := newStreams(context.Background())
		var (
			mu   sync.Mutex
			max  uint64
			wg   sync.WaitGroup
			park = func(ctx context.Context, _ uint64) { <-ctx.Done() }
		)
		for range 8 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				gen, _ := s.start(streamLogs, "c", park)
				mu.Lock()
				max = maxGen(max, gen)
				mu.Unlock()
			}()
		}
		wg.Wait()
		if got := s.current(streamLogs); got != max {
			t.Fatalf("surviving stream has generation %d, want the newest %d", got, max)
		}
		s.pause()
		s.wait()
	}
}

func maxGen(a, b uint64) uint64 {
	if a > b {
		return a
	}
	return b
}

func TestStreamsPausedRefusesStart(t *testing.T) {
	s := newStreams(context.Background())
	s.pause()
	ran := false
	if gen, ok := s.start(streamLogs, "", func(context.Context, uint64) { ran = true }); ok || gen != 0 {
		t.Fatalf("start while paused = %d, %v; want 0, false", gen, ok)
	}
	s.wait()
	if ran || s.active(streamLogs) {
		t.Fatal("a stream started while paused")
	}

	s.resume()
	started, ended := make(chan string, 1), make(chan string, 1)
	if _, ok := s.start(streamLogs, "", blocking(started, ended, "a")); !ok {
		t.Fatal("start refused after resume")
	}
	receive(t, started, "a")
	s.pause()
	receive(t, ended, "a")
	s.wait()
}
