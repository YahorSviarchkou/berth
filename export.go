package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// exportFileName names a log export after the container and the minute it
// was taken: web_2026-12-16_0915.log.
func exportFileName(name, id string, t time.Time) string {
	return containerName(name, id) + "_" + t.Format("2006-01-02_1504") + ".log"
}

// containerName is the container name without the leading slash the Engine
// keeps, or the short ID when the name is empty.
func containerName(name, id string) string {
	if n := strings.TrimPrefix(name, "/"); n != "" {
		return n
	}
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// exportLogFile creates dir if needed, writes the file name in it with
// write and returns its path. A failed export leaves no partial file.
func exportLogFile(dir, name string, write func(w io.Writer) error) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		return "", fmt.Errorf("create %s: %w", path, err)
	}
	err = write(f)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("write %s: %w", path, cerr)
	}
	if err != nil {
		return "", errors.Join(err, removeIfExists(path))
	}
	return path, nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove partial export %s: %w", path, err)
	}
	return nil
}
