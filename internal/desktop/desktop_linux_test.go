//go:build linux

package desktop

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOpenFolderCommand(t *testing.T) {
	got := openFolderCommand("/home/me/my project")
	want := []string{"xdg-open", "/home/me/my project"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("openFolderCommand = %q, want %q", got, want)
	}
}

func TestFileURI(t *testing.T) {
	for path, want := range map[string]string{
		"/home/me/Downloads/shop.log":     "file:///home/me/Downloads/shop.log",
		"/home/me/Загрузки/my shop#1.log": "file:///home/me/%D0%97%D0%B0%D0%B3%D1%80%D1%83%D0%B7%D0%BA%D0%B8/my%20shop%231.log",
		"/tmp/100%.log":                   "file:///tmp/100%25.log",
	} {
		if got := fileURI(path); got != want {
			t.Errorf("fileURI(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestShowFileGone(t *testing.T) {
	err := platform{}.ShowFile(filepath.Join(t.TempDir(), "gone.log"))
	if err == nil || !strings.HasSuffix(err.Error(), "does not exist any more") {
		t.Errorf("ShowFile of a missing file: %v", err)
	}
}

func TestTerminalCommands(t *testing.T) {
	command := []string{"docker", "exec", "-it", "berth-dev-web-1", "sh"}
	got := terminalCommands(command)
	want := [][]string{
		{"x-terminal-emulator", "-e", "docker", "exec", "-it", "berth-dev-web-1", "sh"},
		{"gnome-terminal", "--", "docker", "exec", "-it", "berth-dev-web-1", "sh"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("terminalCommands = %q, want %q", got, want)
	}
	if command[0] != "docker" || len(command) != 5 {
		t.Errorf("terminalCommands changed its input: %q", command)
	}
}

func TestMissingProgramError(t *testing.T) {
	tests := []struct {
		program string
		want    string
	}{
		{"docker", "docker CLI not found: install docker-ce-cli"},
		{"podman", "podman not found"},
	}
	for _, tt := range tests {
		if got := missingProgramError(tt.program).Error(); got != tt.want {
			t.Errorf("missingProgramError(%q) = %q, want %q", tt.program, got, tt.want)
		}
	}
}

func TestDownloadsDir(t *testing.T) {
	const home = "/home/me"
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"configured", "/home/me/Downloads\n", "/home/me/Downloads"},
		{"localised", "/home/me/Загрузки\n", "/home/me/Загрузки"},
		{"empty", "", "/home/me/Downloads"},
		{"blank", "  \n", "/home/me/Downloads"},
		{"home itself", "/home/me\n", "/home/me/Downloads"},
		{"home with slash", "/home/me/\n", "/home/me/Downloads"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := downloadsDir(tt.output, home); got != tt.want {
				t.Errorf("downloadsDir(%q) = %q, want %q", tt.output, got, tt.want)
			}
		})
	}
}
