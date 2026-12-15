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
// stop and stopAll cancel without waiting: they are called from Wails
// callbacks that may run on the main thread, while a stream that emits an
// event may itself be waiting for the main thread.
type streams struct {
	parent context.Context

	mu      sync.Mutex
	running map[string]*stream
	wg      sync.WaitGroup
}

type stream struct {
	cancel context.CancelFunc
}

func newStreams(parent context.Context) *streams {
	return &streams{parent: parent, running: make(map[string]*stream)}
}

// start cancels the stream running under name, if any, and runs run in a
// goroutine with a context that ends on stop, stopAll, a later start under
// the same name, or the end of the parent context.
func (s *streams) start(name string, run func(ctx context.Context)) {
	ctx, cancel := context.WithCancel(s.parent)
	st := &stream{cancel: cancel}

	s.mu.Lock()
	if old := s.running[name]; old != nil {
		old.cancel()
	}
	s.running[name] = st
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		defer cancel()
		run(ctx)
		s.mu.Lock()
		// A replaced stream must not remove its successor.
		if s.running[name] == st {
			delete(s.running, name)
		}
		s.mu.Unlock()
	}()
}

// stop cancels the stream running under name, if any.
func (s *streams) stop(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st := s.running[name]; st != nil {
		st.cancel()
		delete(s.running, name)
	}
}

// stopAll cancels every stream.
func (s *streams) stopAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for name, st := range s.running {
		st.cancel()
		delete(s.running, name)
	}
}

// active reports whether a stream runs under name.
func (s *streams) active(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running[name] != nil
}

// wait blocks until every started goroutine has returned.
func (s *streams) wait() {
	s.wg.Wait()
}
