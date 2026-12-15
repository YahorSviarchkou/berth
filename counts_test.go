package main

import (
	"reflect"
	"testing"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

func TestCounts(t *testing.T) {
	cs := []docker.Container{
		{ID: "a", State: "running"},
		{ID: "b", State: "exited"},
		{ID: "c", State: "running"},
		{ID: "d", State: "created"},
		{ID: "e", State: "paused"},
	}
	if got, want := runningIDs(cs), []string{"a", "c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("runningIDs = %q, want %q", got, want)
	}
	if got, want := trayTooltip(cs), "Berth · 2 running · 3 stopped"; got != want {
		t.Errorf("trayTooltip = %q, want %q", got, want)
	}
	if got, want := trayTooltip(nil), "Berth · 0 running · 0 stopped"; got != want {
		t.Errorf("trayTooltip(nil) = %q, want %q", got, want)
	}
}
