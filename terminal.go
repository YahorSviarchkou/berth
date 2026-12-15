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

// execCommand is the docker CLI command line that opens shell inside the
// named container.
func execCommand(container, shell string) []string {
	return []string{"docker", "exec", "-it", container, shell}
}
