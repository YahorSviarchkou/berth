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

// maxExportSuffix bounds the search for a free export name.
const maxExportSuffix = 1000

// exportLogFile creates dir if needed, writes the log with write to a
// temporary file in it and then moves it to name, or to name with a
// numeric suffix (web_2026-12-16_0915-2.log) when that exists, and returns
// the path. It never replaces an existing file, and a failed export leaves
// no file behind.
func exportLogFile(dir, name string, write func(w io.Writer) error) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, "."+name+".*.part")
	if err != nil {
		return "", fmt.Errorf("create a file in %s: %w", dir, err)
	}
	tmp := f.Name()
	err = write(f)
	if cerr := f.Close(); err == nil && cerr != nil {
		err = fmt.Errorf("write %s: %w", tmp, cerr)
	}
	if err == nil {
		var path string
		if path, err = moveToFreeName(tmp, dir, name); err == nil {
			return path, nil
		}
	}
	return "", errors.Join(err, removeIfExists(tmp))
}

// moveToFreeName renames tmp to the first name in dir that does not exist
// yet. Creating the target with O_EXCL claims it first, because a rename
// would silently replace a file that appeared meanwhile.
func moveToFreeName(tmp, dir, name string) (string, error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for n := 1; n <= maxExportSuffix; n++ {
		candidate := name
		if n > 1 {
			candidate = fmt.Sprintf("%s-%d%s", base, n, ext)
		}
		path := filepath.Join(dir, candidate)
		claim, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("create %s: %w", path, err)
		}
		claim.Close()
		if err := os.Rename(tmp, path); err != nil {
			return "", errors.Join(fmt.Errorf("save %s: %w", path, err), removeIfExists(path))
		}
		return path, nil
	}
	return "", fmt.Errorf("save %s: %d files with that name already exist in %s", name, maxExportSuffix, dir)
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove partial export %s: %w", path, err)
	}
	return nil
}
