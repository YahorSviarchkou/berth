package notices

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// settings is the content of notifications.json. Desktop is nil when the
// user never touched the switch: desktop notifications are then on.
type settings struct {
	Desktop *bool `json:"desktop,omitempty"`
}

// DefaultPath is where the switch is remembered: berth/notifications.json
// in the user's config folder.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find the config folder: %w", err)
	}
	return filepath.Join(dir, "berth", "notifications.json"), nil
}

// loadEnabled reads the switch. A file it cannot read counts as untouched:
// it holds nothing worth stopping for, and the next change writes it anew.
func loadEnabled(path string) bool {
	if path == "" {
		return true
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var st settings
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err != nil {
		log.Printf("read %s: %v", path, err)
		return true
	}
	return st.Desktop == nil || *st.Desktop
}

// saveEnabled writes the switch to a temporary file and renames it over the
// old one, so a crash never leaves half a file behind.
func saveEnabled(path string, on bool) error {
	const what = "remember the notification setting"
	if path == "" {
		return errors.New(what + ": there is no config folder")
	}
	data, err := json.MarshalIndent(settings{Desktop: &on}, "", "  ")
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	// CreateTemp makes the file 0600; the rename keeps that mode.
	tmp, err := os.CreateTemp(dir, ".notifications-*.json")
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	_, werr := tmp.Write(append(data, '\n'))
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}
