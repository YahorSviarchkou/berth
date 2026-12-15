package main

import (
	"fmt"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// stateRunning is the container state the Engine reports for running
// containers.
const stateRunning = "running"

// runningIDs returns the IDs of the running containers in cs.
func runningIDs(cs []docker.Container) []string {
	var ids []string
	for _, c := range cs {
		if c.State == stateRunning {
			ids = append(ids, c.ID)
		}
	}
	return ids
}

// trayTooltip counts cs for the tray: every container that is not running
// counts as stopped.
func trayTooltip(cs []docker.Container) string {
	running := len(runningIDs(cs))
	return fmt.Sprintf("Berth · %d running · %d stopped", running, len(cs)-running)
}
