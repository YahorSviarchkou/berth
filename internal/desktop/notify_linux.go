package desktop

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	notifyService = "org.freedesktop.Notifications"
	notifyPath    = "/org/freedesktop/Notifications"
	// notifyTimeout bounds one call, so a notification daemon that hangs is
	// an error in the log instead of silence.
	notifyTimeout = 10 * time.Second

	// appID names Berth to the desktop: it is the name of the installed
	// berth.desktop and of the icon next to it.
	appID = "berth"
	// clickAction is the action a click on the notification itself invokes.
	clickAction = "default"
)

// notifier sends notifications over D-Bus. It does not use the Wails
// service, which can set neither the icon nor the desktop entry: GNOME then
// finds no app once the window is hidden, and shows a placeholder icon. It
// connects on the first notification, since most runs never send one.
type notifier struct {
	// click is set before the first send and only read after it.
	click func(id string)

	// mu is held over a send, so that the signal of a click never comes
	// before the notification is in shown.
	mu   sync.Mutex
	conn *dbus.Conn
	// shown maps the notifications on screen from the daemon's ID to ours.
	shown map[uint32]string
}

func (n *notifier) send(msg Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if err := n.connectLocked(); err != nil {
		return fmt.Errorf("connect to the session bus: %w", err)
	}
	// 0 is a new notification.
	var replaces uint32
	for shown, id := range n.shown {
		if id == msg.ID {
			replaces = shown
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	var shown uint32
	err := n.conn.Object(notifyService, notifyPath).CallWithContext(ctx, notifyService+".Notify", 0,
		"Berth", replaces, appID, msg.Title, msg.Body,
		[]string{clickAction, "Open"},
		map[string]dbus.Variant{"desktop-entry": dbus.MakeVariant(appID)},
		int32(-1), // the daemon decides how long it stays
	).Store(&shown)
	if err != nil {
		return fmt.Errorf("send notification: %w", err)
	}
	delete(n.shown, replaces)
	n.shown[shown] = msg.ID
	return nil
}

// connectLocked connects to the session bus, again when the last connection
// is gone.
func (n *notifier) connectLocked() error {
	if n.conn != nil && n.conn.Connected() {
		return nil
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	for _, member := range []string{"ActionInvoked", "NotificationClosed"} {
		if err := conn.AddMatchSignal(dbus.WithMatchInterface(notifyService), dbus.WithMatchMember(member)); err != nil {
			return errors.Join(err, conn.Close())
		}
	}
	signals := make(chan *dbus.Signal, 16)
	conn.Signal(signals)
	n.conn, n.shown = conn, make(map[uint32]string)
	go n.listen(signals)
	return nil
}

// listen handles the daemon's signals until the connection closes.
func (n *notifier) listen(signals <-chan *dbus.Signal) {
	for s := range signals {
		if len(s.Body) < 2 {
			continue
		}
		shown, ok := s.Body[0].(uint32)
		if !ok {
			continue
		}
		n.mu.Lock()
		id, ours := n.shown[shown]
		// Either way it leaves the screen.
		delete(n.shown, shown)
		n.mu.Unlock()
		if ours && s.Name == notifyService+".ActionInvoked" && s.Body[1] == clickAction && n.click != nil {
			n.click(id)
		}
	}
}
