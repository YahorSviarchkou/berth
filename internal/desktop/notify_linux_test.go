//go:build linux

package desktop

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// call is one Notify a daemon got.
type call struct {
	app, icon, title, body, entry string
	replaces                      uint32
}

// daemon is a notification daemon that answers with the IDs 1, 2, 3….
type daemon struct {
	conn  *dbus.Conn
	calls chan call
	next  uint32
}

func (d *daemon) Notify(app string, replaces uint32, icon, title, body string, actions []string, hints map[string]dbus.Variant, timeout int32) (uint32, *dbus.Error) {
	entry, _ := hints["desktop-entry"].Value().(string)
	d.calls <- call{app: app, icon: icon, title: title, body: body, entry: entry, replaces: replaces}
	if replaces != 0 {
		return replaces, nil
	}
	d.next++
	return d.next, nil
}

func (d *daemon) emit(t *testing.T, member string, args ...any) {
	t.Helper()
	if err := d.conn.Emit(notifyPath, notifyService+"."+member, args...); err != nil {
		t.Fatal(err)
	}
}

// privateBus starts a session bus for the test, so nothing shows on the
// desktop it runs on.
func privateBus(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("no dbus-daemon")
	}
	cmd := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
}

func startDaemon(t *testing.T) *daemon {
	t.Helper()
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	d := &daemon{conn: conn, calls: make(chan call, 8)}
	if err := conn.Export(d, notifyPath, notifyService); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.RequestName(notifyService, dbus.NameFlagDoNotQueue); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestNotifier(t *testing.T) {
	privateBus(t)

	clicks := make(chan string, 8)
	n := &notifier{click: func(id string) { clicks <- id }}
	send := func(id, title string) {
		t.Helper()
		if err := n.send(Notification{ID: id, Title: title}); err != nil {
			t.Fatal(err)
		}
	}

	if err := n.send(Notification{ID: "a", Title: "early"}); err == nil {
		t.Error("no error without a notification daemon")
	}

	// A daemon that starts later is found.
	d := startDaemon(t)
	want := func(w call) {
		t.Helper()
		w.app, w.icon, w.entry = "Berth", "berth", "berth"
		if got := <-d.calls; got != w {
			t.Errorf("sent %+v, want %+v", got, w)
		}
	}
	send("a", "api failed")
	want(call{title: "api failed"})
	send("b", "web failed")
	want(call{title: "web failed"})
	send("a", "api failed again")
	want(call{title: "api failed again", replaces: 1})

	// Neither a dismissal nor somebody else's notification is a click.
	d.emit(t, "NotificationClosed", uint32(2), uint32(2))
	d.emit(t, "ActionInvoked", uint32(9), clickAction)
	d.emit(t, "ActionInvoked", uint32(1), clickAction)
	select {
	case id := <-clicks:
		if id != "a" {
			t.Errorf("click on %q, want a", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the click did not arrive")
	}

	// Both are gone from the screen, so nothing is replaced.
	send("b", "web failed")
	want(call{title: "web failed"})
	send("a", "api failed")
	want(call{title: "api failed"})
}

func TestSessionBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nonexistent/bus")
	if err := SessionBus(); err == nil {
		t.Error("no error without a session bus")
	}
	privateBus(t)
	if err := SessionBus(); err != nil {
		t.Error(err)
	}
}
