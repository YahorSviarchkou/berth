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
	if _, err := os.Stat(filepath.Join(dir, "web.log")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("partial file left behind: %v", err)
	}
}
