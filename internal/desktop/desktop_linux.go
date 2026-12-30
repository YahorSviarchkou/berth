package desktop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

// showTimeout bounds the call to a file manager that may have to start.
const showTimeout = 5 * time.Second

type platform struct {
	notifier *notifier
}

func newPlatform() platform {
	return platform{notifier: &notifier{}}
}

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

// ShowFile asks the file manager over D-Bus, which selects the file; without
// an answer it opens the folder.
func (p platform) ShowFile(path string) error {
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("file %s does not exist any more", path)
		}
		return fmt.Errorf("show file %s: %w", path, err)
	}
	if err := showItem(path); err != nil {
		log.Printf("show %s in the file manager: %v; opening its folder", path, err)
		return p.OpenFolder(filepath.Dir(path))
	}
	return nil
}

// showItem calls org.freedesktop.FileManager1, which Files and most other
// file managers implement.
func showItem(path string) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), showTimeout)
	defer cancel()
	return conn.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1").
		CallWithContext(ctx, "org.freedesktop.FileManager1.ShowItems", 0, []string{fileURI(path)}, "").Err
}

// fileURI is path as a file URI: spaces, letters outside ASCII and % are
// escaped.
func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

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

func (platform) CanNotify() bool {
	return true
}

func (p platform) OnNotificationClick(click func(id string)) {
	p.notifier.click = click
}

func (p platform) Notify(n Notification) error {
	return p.notifier.send(n)
}

// SessionBus reports why there is no D-Bus session bus, or nil when there is
// one. Without one Berth has no notifications and cannot find a copy of
// itself that runs already.
func SessionBus() error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	return conn.Close()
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
