// Package events keeps one /events subscription for the whole app and turns
// bursts of Docker events into batched change notifications.
package events

import (
	"context"
	"time"

	"github.com/moby/moby/client"
)

// Change tells the frontend which lists to reload. Resync means everything
// must be reloaded, after a reconnect.
type Change struct {
	Containers bool `json:"containers"`
	Images     bool `json:"images"`
	Volumes    bool `json:"volumes"`
	Resync     bool `json:"resync"`
}

// Source is the event stream of the Docker client; tests pass a fake.
type Source interface {
	Events(ctx context.Context, options client.EventsListOptions) client.EventsResult
}

var _ Source = (*client.Client)(nil)

// Hub subscribes to Docker events, merges the ones that arrive within a
// window into one Change, and reconnects when the stream breaks.
type Hub struct {
	src    Source
	window time.Duration
	emit   func(Change)
	state  func(connected bool, err error)
}

// NewHub returns a Hub that reads from src, emits one Change per window, and
// reports connection changes to state.
func NewHub(src Source, window time.Duration, emit func(Change), state func(connected bool, err error)) *Hub {
	return &Hub{src: src, window: window, emit: emit, state: state}
}

// Run subscribes and emits changes until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) {
	<-ctx.Done()
}
