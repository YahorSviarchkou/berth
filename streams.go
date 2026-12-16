package main

import (
	"context"
	"sync"
)

// Names of the streams App runs; each name has at most one stream at a
// time.
const (
	streamListStats      = "stats:list"
	streamContainerStats = "stats:container"
	streamLogs           = "logs"
)

// streams runs named long-lived streams under one parent context. Starting
// a name replaces the stream that ran under it, so a screen that switches
// containers never leaves the old stream behind.
//
// Every start gets a generation, allocated under the same lock that
// registers the stream, so the stream that survives a race of starts always
// has the newest generation. Stops that name a generation or a container
// ID leave a newer stream alone, since a stop from a screen that went away
// can reach Go after the start of the screen that replaced it.
//
// stop and pause cancel without waiting: they are called from Wails
// callbacks that may run on the main thread, while a stream that emits an
// event may itself be waiting for the main thread.
type streams struct {
	parent context.Context

	mu      sync.Mutex
	running map[string]*stream
	gen     uint64
	// paused refuses new streams while the window is hidden.
	paused bool
	wg     sync.WaitGroup
}

type stream struct {
	cancel context.CancelFunc
	gen    uint64
	// id is the container the stream follows, empty when it follows none.
	id string
}

func newStreams(parent context.Context) *streams {
	return &streams{parent: parent, running: make(map[string]*stream)}
}

// start cancels the stream running under name, if any, and runs run in a
// goroutine with a context that ends on a stop, pause, a later start under
// the same name, or the end of the parent context. id names the container
// the stream follows, for stopID. It returns the generation of the new
// stream, which run also receives; the generations of one streams only
// increase. While paused it starts nothing and returns 0 and false.
func (s *streams) start(name, id string, run func(ctx context.Context, gen uint64)) (uint64, bool) {
	s.mu.Lock()
	if s.paused {
		s.mu.Unlock()
		return 0, false
	}
	ctx, cancel := context.WithCancel(s.parent)
	s.gen++
	st := &stream{cancel: cancel, gen: s.gen, id: id}
	if old := s.running[name]; old != nil {
		old.cancel()
	}
	s.running[name] = st
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer cancel()
		run(ctx, st.gen)
		s.mu.Lock()
		// A replaced stream must not remove its successor.
		if s.running[name] == st {
			delete(s.running, name)
		}
		s.mu.Unlock()
	}()
	return st.gen, true
}

// stop cancels the stream running under name, if any.
func (s *streams) stop(name string) {
	s.stopIf(name, func(*stream) bool { return true })
}

// stopGen cancels the stream running under name only if it has generation
// gen.
func (s *streams) stopGen(name string, gen uint64) {
	s.stopIf(name, func(st *stream) bool { return st.gen == gen })
}

// stopID cancels the stream running under name only if it follows
// container id.
func (s *streams) stopID(name, id string) {
	s.stopIf(name, func(st *stream) bool { return st.id == id })
}

func (s *streams) stopIf(name string, match func(*stream) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.running[name]; st != nil && match(st) {
		st.cancel()
		delete(s.running, name)
	}
}

// pause cancels every stream and refuses new ones until resume.
func (s *streams) pause() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = true
	for name, st := range s.running {
		st.cancel()
		delete(s.running, name)
	}
}

// resume lets streams start again after pause.
func (s *streams) resume() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.paused = false
}

// current returns the generation of the stream running under name, 0 when
// none runs.
func (s *streams) current(name string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.running[name]; st != nil {
		return st.gen
	}
	return 0
}

// active reports whether a stream runs under name.
func (s *streams) active(name string) bool {
	return s.current(name) != 0
}

// wait blocks until every started goroutine has returned.
func (s *streams) wait() {
	s.wg.Wait()
}
