//go:build linux

package desktop

import (
	"errors"
	"reflect"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

func TestIsClick(t *testing.T) {
	click := notifications.NotificationResponse{ID: "run-shop", ActionIdentifier: notifications.DefaultActionIdentifier}
	if !isClick(notifications.NotificationResult{Response: click}) {
		t.Error("a click on the notification does not count")
	}
	if isClick(notifications.NotificationResult{Response: click, Error: errors.New("bus gone")}) {
		t.Error("an error counts as a click")
	}
}

func TestOpenFolderCommand(t *testing.T) {
	got := openFolderCommand("/home/me/my project")
	want := []string{"xdg-open", "/home/me/my project"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("openFolderCommand = %q, want %q", got, want)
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
