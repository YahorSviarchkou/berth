package main

import "fmt"

// checkShell allows only the shells OpenTerminal may start inside a
// container.
func checkShell(shell string) error {
	switch shell {
	case "sh", "bash", "ash":
		return nil
	}
	return fmt.Errorf("shell %q is not supported: choose sh, bash or ash", shell)
}

// execCommand is the docker CLI command line that opens shell inside
// container id on the Engine at host. The host is passed explicitly so the
// CLI reaches the Engine Berth shows even when its own environment or
// context differs.
func execCommand(host, id, shell string) []string {
	return []string{"docker", "-H", host, "exec", "-it", id, shell}
}
