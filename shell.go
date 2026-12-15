package main

import (
	"context"
	"log"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// shell ties the window and the tray icon to the App: closing the window
// hides it to the tray, and every way the window hides or comes back
// switches the streams through App.setVisible.
type shell struct {
	app    *application.App
	window *application.WebviewWindow
	tray   *application.SystemTray
	berth  *App
	notice closeNotice
	// quitting lets the window close for real once Quit Berth was chosen.
	quitting atomic.Bool
}

// newShell creates the tray icon and menu and hooks the window events.
func newShell(app *application.App, window *application.WebviewWindow, berth *App, trayIcon []byte) *shell {
	s := &shell{app: app, window: window, berth: berth}

	menu := app.NewMenu()
	menu.Add("Open Berth").OnClick(func(*application.Context) { s.show() })
	menu.Add("Quit Berth").OnClick(func(*application.Context) { s.quit() })

	// TODO(linux): check on Ubuntu that the icon shows in the GNOME top bar
	// (it needs the AppIndicator extension) and that a click opens Berth.
	s.tray = app.SystemTray.New()
	s.tray.SetIcon(trayIcon)
	s.tray.SetTooltip("Berth")
	s.tray.SetMenu(menu)
	// Windows and Linux open the menu on a right click by default; a left
	// click brings the window back.
	s.tray.OnClick(s.show)

	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if s.quitting.Load() {
			return
		}
		e.Cancel()
		s.hide()
	})
	hidden := func(*application.WindowEvent) { berth.setVisible(false) }
	window.OnWindowEvent(events.Common.WindowMinimise, hidden)
	window.OnWindowEvent(events.Common.WindowHide, hidden)
	// Restore also fires when a maximised window is restored; setVisible
	// ignores it then.
	// TODO(linux): the GTK3 build reports no minimise or restore, so a
	// minimised window keeps its streams; check on Ubuntu.
	shown := func(*application.WindowEvent) {
		if window.IsVisible() && !window.IsMinimised() {
			berth.setVisible(true)
		}
	}
	window.OnWindowEvent(events.Common.WindowUnMinimise, shown)
	window.OnWindowEvent(events.Common.WindowRestore, shown)
	window.OnWindowEvent(events.Common.WindowShow, shown)

	app.OnShutdown(s.notice.close)
	return s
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

func (s *shell) hide() {
	s.window.Hide()
	s.berth.setVisible(false)
	s.notice.show(s.app.Context())
}

func (s *shell) quit() {
	s.quitting.Store(true)
	s.berth.streams.stopAll()
	s.app.Quit()
}

// closeNotice tells the user, once per run, that closing the window left
// Berth running in the tray. The notification service starts on first use
// only: on Windows it registers a toast activator, on Linux it connects to
// D-Bus, and most runs never need either.
type closeNotice struct {
	once sync.Once
	mu   sync.Mutex
	svc  *notifications.NotificationService
}

func (n *closeNotice) show(ctx context.Context) {
	n.once.Do(func() {
		go n.send(ctx)
	})
}

// TODO(linux): check on Ubuntu that the notification shows in GNOME.
func (n *closeNotice) send(ctx context.Context) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	svc := notifications.New()
	if err := svc.ServiceStartup(ctx, application.ServiceOptions{}); err != nil {
		log.Printf("notifications: %v", err)
		return
	}
	n.svc = svc
	err := svc.SendNotification(notifications.NotificationOptions{
		ID:    "berth-still-running",
		Title: "Berth is still running",
		Body:  "It lives in the tray now. Open it from the tray icon, or choose Quit there to exit.",
	})
	if err != nil {
		log.Printf("notifications: %v", err)
	}
}

// close shuts the notification service down if it was started.
func (n *closeNotice) close() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.svc == nil {
		return
	}
	if err := n.svc.ServiceShutdown(); err != nil {
		log.Printf("notifications: %v", err)
	}
	n.svc = nil
}
