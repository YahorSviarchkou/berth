package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExportFileName(t *testing.T) {
	at := time.Date(2026, 12, 16, 9, 5, 42, 0, time.Local)
	tests := []struct {
		name, id, want string
	}{
		{"berth-dev-web-1", "abc", "berth-dev-web-1_2026-12-16_0905.log"},
		{"/berth-dev-web-1", "abc", "berth-dev-web-1_2026-12-16_0905.log"},
		{"", "0123456789abcdef0123", "0123456789ab_2026-12-16_0905.log"},
		{"/", "abc", "abc_2026-12-16_0905.log"},
	}
	for _, tt := range tests {
		if got := exportFileName(tt.name, tt.id, at); got != tt.want {
			t.Errorf("exportFileName(%q, %q) = %q, want %q", tt.name, tt.id, got, tt.want)
		}
	}
}

func TestExportLogFileWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Downloads")
	path, err := exportLogFile(dir, "web.log", func(w io.Writer) error {
		_, err := fmt.Fprint(w, "line 1\nline 2\n")
		return err
	})
	if err != nil {
		t.Fatalf("exportLogFile: %v", err)
	}
	if path != filepath.Join(dir, "web.log") {
		t.Errorf("path = %q", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "line 1\nline 2\n" {
		t.Errorf("content = %q", data)
	}
}

func TestExportLogFileRemovesPartialFile(t *testing.T) {
	dir := t.TempDir()
	failure := errors.New("engine went away")
	path, err := exportLogFile(dir, "web.log", func(w io.Writer) error {
		fmt.Fprint(w, "half a log")
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("err = %v, want %v", err, failure)
	}
	if path != "" {
		t.Errorf("path = %q, want empty", path)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("files left behind: %v", entries)
	}
}

func writeText(text string) func(w io.Writer) error {
	return func(w io.Writer) error {
		_, err := fmt.Fprint(w, text)
		return err
	}
}

func TestExportLogFileKeepsEarlierExports(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "web.log"), []byte("first"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "web-2.log"), []byte("second"), 0o644); err != nil {
		t.Fatal(err)
	}

	path, err := exportLogFile(dir, "web.log", writeText("third"))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "web-3.log"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	for name, want := range map[string]string{"web.log": "first", "web-2.log": "second", "web-3.log": "third"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}

	// A failed export touches none of them.
	if _, err := exportLogFile(dir, "web.log", func(w io.Writer) error { return errors.New("gone") }); err == nil {
		t.Fatal("want an error")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 3 {
		t.Errorf("files after a failed export: %v", entries)
	}
}

func TestExportLogFileWritesNoPartialTarget(t *testing.T) {
	dir := t.TempDir()
	_, err := exportLogFile(dir, "web.log", func(w io.Writer) error {
		fmt.Fprint(w, "half")
		// While the log is written, the export name must not exist yet.
		if _, err := os.Stat(filepath.Join(dir, "web.log")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("web.log exists before the export finished: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
