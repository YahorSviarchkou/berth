package desktop

import "errors"

var errNotImplemented = errors.New("not implemented")

type platform struct{}

// TODO(linux): implement with xdg-open, x-terminal-emulator (fallback
// gnome-terminal) and xdg-user-dir DOWNLOAD, and check them on Ubuntu.

func (platform) OpenFolder(path string) error {
	return errNotImplemented
}

func (platform) OpenTerminal(command []string) error {
	return errNotImplemented
}

func (platform) DownloadsDir() (string, error) {
	return "", errNotImplemented
}
