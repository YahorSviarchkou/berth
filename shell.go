package main

import (
	"errors"
	"log"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/YahorSviarchkou/berth/internal/desktop"
)

// shell ties the window and the tray icon to the App: closing the window
// hides it to the tray, and every way the window hides or comes back
// switches the streams through App.setVisible.
type shell struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray
	berth  *App
	// notice shows the first-close notification once per run.
	notice sync.Once
	// quitting lets the window close for real once Quit Berth was chosen.
	quitting atomic.Bool
}

// newShell creates the tray icon and menu and hooks the window events.
func newShell(app *application.App, window *application.WebviewWindow, berth *App, trayIcon []byte, version string) *shell {
	s := &shell{app: app, window: window, berth: berth}

	menu := app.NewMenu()
	menu.Add("Berth " + version).SetEnabled(false)
	menu.Add("Check for updates…").OnClick(func(*application.Context) { s.checkForUpdates() })
	menu.AddSeparator()
	menu.Add("Open Berth").OnClick(func(*application.Context) { s.show() })
	menu.Add("Quit Berth").OnClick(func(*application.Context) { s.quit() })

	// GNOME shows the icon with the AppIndicator extension, which Ubuntu has
	// on, and opens the menu on any click.
	s.tray = app.SystemTray.New()
	s.tray.SetIcon(trayIcon)
	s.tray.SetTooltip("Berth")
	s.tray.SetMenu(menu)
	// Elsewhere a right click opens the menu by default; a left click brings
	// the window back.
	s.tray.OnClick(s.show)

	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if s.quitting.Load() {
			return
		}
		e.Cancel()
		s.hide()
	})
	// Wails delivers window events from separate goroutines, so a hide can
	// arrive after the show that followed it: both handlers check the
	// window's state now before they act on the event.
	hidden := func(*application.WindowEvent) { applyIfCurrent(window, false, berth.setVisible) }
	window.OnWindowEvent(events.Common.WindowMinimise, hidden)
	window.OnWindowEvent(events.Common.WindowHide, hidden)
	// Restore also fires when a maximised window is restored; setVisible
	// ignores it then.
	// GTK3 on Wayland reports no minimise or restore, so there a minimised
	// window keeps its streams: about 2 KB/s for the list, and no CPU to
	// speak of. A window closed to the tray stops them.
	shown := func(*application.WindowEvent) { applyIfCurrent(window, true, berth.setVisible) }
	window.OnWindowEvent(events.Common.WindowUnMinimise, shown)
	window.OnWindowEvent(events.Common.WindowRestore, shown)
	window.OnWindowEvent(events.Common.WindowShow, shown)

	berth.desktop.OnNotificationClick(s.openNotification)

	return s
}

// windowState is the part of the window applyIfCurrent reads.
type windowState interface {
	IsVisible() bool
	IsMinimised() bool
}

// applyIfCurrent calls set(visible) only if the window is in that state
// now: shown means visible and not minimised.
func applyIfCurrent(w windowState, visible bool, set func(visible bool)) {
	if (w.IsVisible() && !w.IsMinimised()) == visible {
		set(visible)
	}
}

// setTooltip shows text on the tray icon.
func (s *shell) setTooltip(text string) {
	s.tray.SetTooltip(text)
}

func (s *shell) show() {
	s.window.Show()
	if s.window.IsMinimised() {
		s.window.UnMinimise()
	}
	s.window.Focus()
	s.berth.setVisible(true)
}

// checkForUpdates shows the window with the version popover open, which
// starts the check, so the answer appears where the user can act on it.
func (s *shell) checkForUpdates() {
	s.show()
	s.berth.requestUpdateCheck()
}

// openNotification answers a click on the desktop notification id: it shows
// the window and leads to what the notification was about.
func (s *shell) openNotification(id string) {
	s.show()
	s.berth.openNotice(id)
}

func (s *shell) hide() {
	s.window.Hide()
	s.berth.setVisible(false)
	s.notice.Do(func() { go s.notifyStillRunning() })
}

func (s *shell) quit() {
	s.quitting.Store(true)
	s.berth.streams.pause()
	s.app.Quit()
}

// notifyStillRunning tells the user that closing the window left Berth
// running in the tray, unless desktop notifications are switched off. Only
// Linux shows it.
func (s *shell) notifyStillRunning() {
	if !s.berth.notices.State().Desktop {
		return
	}
	err := s.berth.desktop.Notify(desktop.Notification{
		ID:    "still-running",
		Title: "Berth is still running",
		Body:  "It lives in the tray now. Open it from the tray icon, or choose Quit there to exit.",
	})
	if err != nil && !errors.Is(err, desktop.ErrUnsupported) {
		log.Printf("notification: %v", err)
	}
}
