//go:build !linux

package desktop

import (
	"fmt"
	"os"
	"path/filepath"
)

type platform struct{}

func newPlatform() platform {
	return platform{}
}

func (platform) OpenFolder(path string) error {
	return ErrUnsupported
}

func (platform) ShowFile(path string) error {
	return ErrUnsupported
}

func (platform) OpenTerminal(command []string) error {
	return ErrUnsupported
}

// CanNotify is false here: notifications go over D-Bus, on Linux only.
func (platform) CanNotify() bool {
	return false
}

func (platform) OnNotificationClick(click func(id string)) {}

func (platform) Notify(n Notification) error {
	return ErrUnsupported
}

// SessionBus is nil here: only Linux needs D-Bus.
func SessionBus() error {
	return nil
}

// DownloadsDir works here too, so log export can be tried while developing
// on Windows.
func (platform) DownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	return filepath.Join(home, "Downloads"), nil
}
