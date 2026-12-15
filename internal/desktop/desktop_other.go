//go:build !linux

package desktop

import (
	"fmt"
	"os"
	"path/filepath"
)

type platform struct{}

func (platform) OpenFolder(path string) error {
	return ErrUnsupported
}

func (platform) OpenTerminal(command []string) error {
	return ErrUnsupported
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
