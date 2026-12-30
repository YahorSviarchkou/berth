// Package desktop holds everything that depends on the operating system:
// opening folders and terminals, desktop notifications, and the Downloads
// folder. Berth implements it for Linux only; other systems get a stub so
// development builds run.
package desktop

import "errors"

// ErrUnsupported is returned by actions that exist on Linux only.
var ErrUnsupported = errors.New("available on Linux only")

// Notification is a desktop notification. One with the ID of an earlier one
// replaces it on screen. Title is plain text; the desktop may read markup in
// Body, so Body takes only text that cannot hold any, such as container
// names.
type Notification struct {
	ID, Title, Body string
}

// Desktop opens things in the user's desktop environment.
type Desktop interface {
	// OpenFolder opens path in the file manager.
	OpenFolder(path string) error
	// ShowFile opens the folder of the file path in the file manager, with
	// the file selected where the file manager can.
	ShowFile(path string) error
	// OpenTerminal opens a terminal window that runs command, the program
	// first and then its arguments.
	OpenTerminal(command []string) error
	// DownloadsDir returns the folder exports are written to.
	DownloadsDir() (string, error)
	// CanNotify reports whether Notify works on this system.
	CanNotify() bool
	// OnNotificationClick sets what a click on a notification calls, with
	// the notification's ID. Set it before the first Notify.
	OnNotificationClick(click func(id string))
	// Notify shows a desktop notification.
	Notify(n Notification) error
}

// New returns the Desktop for the current operating system.
func New() Desktop {
	return newPlatform()
}
