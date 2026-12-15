// Package desktop holds everything that depends on the operating system:
// opening folders and terminals, desktop notifications, and the Downloads
// folder. Berth implements
// it for Linux only; other systems get a stub so development builds run.
package desktop

import "errors"

// ErrUnsupported is returned by actions that exist on Linux only.
var ErrUnsupported = errors.New("available on Linux only")

// Desktop opens things in the user's desktop environment.
type Desktop interface {
	// OpenFolder opens path in the file manager.
	OpenFolder(path string) error
	// OpenTerminal opens a terminal window that runs command, the program
	// first and then its arguments.
	OpenTerminal(command []string) error
	// DownloadsDir returns the folder exports are written to.
	DownloadsDir() (string, error)
	// Notify shows a desktop notification. It needs the running Wails
	// application.
	Notify(title, body string) error
}

// New returns the Desktop for the current operating system.
func New() Desktop {
	return newPlatform()
}
