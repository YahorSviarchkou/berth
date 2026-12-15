package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

type platform struct {
	notifier *notifier
}

func newPlatform() platform {
	return platform{notifier: &notifier{}}
}

// TODO(linux): check on Ubuntu that xdg-open shows the folder in Files.
func (platform) OpenFolder(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("folder %s does not exist", path)
		}
		return fmt.Errorf("open folder %s: %w", path, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", path)
	}
	return startDetached(openFolderCommand(path))
}

// TODO(linux): check on Ubuntu which terminal x-terminal-emulator opens and
// that the docker exec session stays interactive in it.
func (platform) OpenTerminal(command []string) error {
	if len(command) == 0 {
		return errors.New("no command to run in the terminal")
	}
	if _, err := exec.LookPath(command[0]); err != nil {
		return missingProgramError(command[0])
	}
	for _, args := range terminalCommands(command) {
		if _, err := exec.LookPath(args[0]); err != nil {
			continue
		}
		return startDetached(args)
	}
	return errors.New("no terminal emulator found: install gnome-terminal")
}

// TODO(linux): check on Ubuntu that xdg-user-dir DOWNLOAD resolves a
// localised Downloads folder.
func (platform) DownloadsDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home folder: %w", err)
	}
	out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output()
	if err != nil {
		out = nil
	}
	return downloadsDir(string(out), home), nil
}

// TODO(linux): check on Ubuntu that the notification shows in GNOME.
func (p platform) Notify(title, body string) error {
	return p.notifier.send(title, body)
}

// notifier sends notifications through the Wails notifications service over
// D-Bus. The service is not registered with the application: it starts on
// the first notification, since most runs never send one, and its D-Bus
// connection then lives until the process exits.
type notifier struct {
	once  sync.Once
	svc   *notifications.NotificationService
	err   error
	count atomic.Uint64
}

func (n *notifier) send(title, body string) error {
	n.once.Do(func() {
		svc := notifications.New()
		if err := svc.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
			n.err = fmt.Errorf("start notifications: %w", err)
			return
		}
		n.svc = svc
	})
	if n.err != nil {
		return n.err
	}
	err := n.svc.SendNotification(notifications.NotificationOptions{
		// Each notification gets its own ID, so a new one never replaces an
		// earlier one still on screen.
		ID:    fmt.Sprintf("berth-%d", n.count.Add(1)),
		Title: title,
		Body:  body,
	})
	if err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	return nil
}

// openFolderCommand is the command line that shows path in the file
// manager.
func openFolderCommand(path string) []string {
	return []string{"xdg-open", path}
}

// terminalCommands lists the terminal command lines to try in order, each
// running command: the Debian alternative first, then GNOME's terminal.
func terminalCommands(command []string) [][]string {
	return [][]string{
		append([]string{"x-terminal-emulator", "-e"}, command...),
		append([]string{"gnome-terminal", "--"}, command...),
	}
}

// missingProgramError says which package provides a program Berth runs in
// the terminal.
func missingProgramError(program string) error {
	if program == "docker" {
		return errors.New("docker CLI not found: install docker-ce-cli")
	}
	return fmt.Errorf("%s not found", program)
}

// downloadsDir picks the Downloads folder from the output of xdg-user-dir
// DOWNLOAD. xdg-user-dir prints the home folder itself when the folder is
// not configured, so that counts as missing too.
func downloadsDir(xdgOutput, home string) string {
	dir := strings.TrimSpace(xdgOutput)
	if dir == "" || filepath.Clean(dir) == filepath.Clean(home) {
		return filepath.Join(home, "Downloads")
	}
	return dir
}

// startDetached starts a program that outlives the call and reaps it in the
// background so it does not stay a zombie.
func startDetached(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s: %w", args[0], err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
