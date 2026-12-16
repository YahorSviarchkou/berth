package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

var start = time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)

// server answers every request with body and the status, and counts the
// requests and checks their headers.
type server struct {
	*httptest.Server
	hits atomic.Int32
}

func newServer(t *testing.T, status int, body string) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
			t.Errorf("Accept = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != "Berth/0.2.0" {
			t.Errorf("User-Agent = %q", got)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func newChecker(t *testing.T, current, url string) (*Checker, *time.Time) {
	t.Helper()
	t.Setenv(DisableEnv, "")
	now := start
	c := &Checker{
		current: current,
		path:    filepath.Join(t.TempDir(), "berth", stateFile),
		url:     url,
		client:  &http.Client{Timeout: time.Second},
		now:     func() time.Time { return now },
	}
	return c, &now
}

func releases(t *testing.T, rs ...map[string]any) string {
	t.Helper()
	b, err := json.Marshal(rs)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func rel(tag string, draft, pre bool) map[string]any {
	return map[string]any{"tag_name": tag, "draft": draft, "prerelease": pre}
}

func TestCheckPicksNewestRelease(t *testing.T) {
	for _, tc := range []struct {
		name string
		body []map[string]any
		want string // "" for no notice
	}{
		{"newest of several, not first in the list", []map[string]any{
			rel("v0.2.1", false, true), rel("v0.10.0", false, true), rel("v0.3.0", false, true),
		}, "0.10.0"},
		{"drafts skipped", []map[string]any{
			rel("v0.9.0", true, false), rel("v0.2.2", false, true),
		}, "0.2.2"},
		{"pre-release tag counts", []map[string]any{
			rel("v0.3.0-rc.1", false, true), rel("v0.2.1", false, true),
		}, "0.3.0-rc.1"},
		{"release beats its own pre-release", []map[string]any{
			rel("v0.3.0-rc.1", false, true), rel("v0.3.0", false, false),
		}, "0.3.0"},
		{"pre-release of the running version is older", []map[string]any{
			rel("v0.2.0-rc.2", false, true),
		}, ""},
		{"same version", []map[string]any{rel("v0.2.0", false, true)}, ""},
		{"older only", []map[string]any{rel("v0.1.0", false, true)}, ""},
		{"tags that are not versions skipped", []map[string]any{
			rel("nightly", false, true), rel("v0.2.5", false, true),
		}, "0.2.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, http.StatusOK, releases(t, tc.body...))
			c, _ := newChecker(t, "0.2.0", srv.URL)
			n, err := c.Check(context.Background())
			if err != nil {
				t.Fatalf("Check: %v", err)
			}
			got := ""
			if n != nil {
				got = n.Version
				if n.URL != HelpURL || n.Dismissed {
					t.Errorf("notice = %+v", n)
				}
			}
			if got != tc.want {
				t.Errorf("notice version = %q, want %q", got, tc.want)
			}
			if c.Notice() == nil != (tc.want == "") {
				t.Errorf("Notice() = %+v after Check", c.Notice())
			}
		})
	}
}

func TestCheckOncePerInterval(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, now := newChecker(t, "0.2.0", srv.URL)

	for i, step := range []time.Duration{0, time.Hour, Interval - time.Minute} {
		*now = start.Add(step)
		// A fresh Checker, as on the next start of Berth.
		c2 := &Checker{current: c.current, path: c.path, url: c.url, client: c.client, now: c.now}
		n, err := c2.Check(context.Background())
		if err != nil || n == nil || n.Version != "0.2.1" {
			t.Fatalf("check %d: notice %+v, err %v", i, n, err)
		}
	}
	if got := srv.hits.Load(); got != 1 {
		t.Fatalf("%d requests within a day, want 1", got)
	}

	*now = start.Add(Interval)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := srv.hits.Load(); got != 2 {
		t.Fatalf("%d requests after a day, want 2", got)
	}

	// A clock moved back behind the last check asks again.
	*now = start.Add(-time.Hour)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := srv.hits.Load(); got != 3 {
		t.Fatalf("%d requests after the clock moved back, want 3", got)
	}
}

func TestCheckAfterUpgradeDropsNotice(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)
	if n, _ := c.Check(context.Background()); n == nil {
		t.Fatal("no notice for 0.2.0")
	}
	// The user installed 0.2.1 within the day: the stored answer is used,
	// and it is no longer newer.
	up := &Checker{current: "0.2.1", path: c.path, url: c.url, client: c.client, now: c.now}
	if n, err := up.Check(context.Background()); n != nil || err != nil {
		t.Fatalf("after the upgrade: notice %+v, err %v", n, err)
	}
	if srv.hits.Load() != 1 {
		t.Fatalf("%d requests, want 1", srv.hits.Load())
	}
}

func TestCheckDisabled(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v9.0.0", false, true)))
	for _, tc := range []struct {
		name, version, env string
	}{
		{"dev build", "dev", ""},
		{"opt-out", "0.2.0", "1"},
		{"opt-out with another value", "0.2.0", "yes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newChecker(t, tc.version, srv.URL)
			t.Setenv(DisableEnv, tc.env)
			if c.Enabled() {
				t.Error("Enabled() = true")
			}
			n, err := c.Check(context.Background())
			if n != nil || err != nil {
				t.Errorf("Check = %+v, %v", n, err)
			}
			called := false
			c.Run(context.Background(), 0, func(Notice) { called = true })
			if called {
				t.Error("Run reported a notice")
			}
			if _, err := os.Stat(c.path); !os.IsNotExist(err) {
				t.Errorf("state file written: %v", err)
			}
		})
	}
	if got := srv.hits.Load(); got != 0 {
		t.Errorf("%d requests while disabled", got)
	}

	c, _ := newChecker(t, "0.2.0", srv.URL)
	t.Setenv(DisableEnv, "0")
	if !c.Enabled() {
		t.Error(DisableEnv + "=0 disabled the check")
	}
}

func TestCheckFailuresAreQuiet(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"rate limit", http.StatusForbidden, `{"message":"API rate limit exceeded"}`},
		{"server error", http.StatusBadGateway, ""},
		{"bad JSON", http.StatusOK, `{"not":"a list"`},
		{"no releases", http.StatusOK, `[]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, tc.status, tc.body)
			c, now := newChecker(t, "0.2.0", srv.URL)
			if err := c.save(state{LastCheck: start.Add(-2 * Interval), Latest: "0.2.1"}); err != nil {
				t.Fatal(err)
			}

			n, err := c.Check(context.Background())
			if err == nil {
				t.Error("Check returned no error")
			}
			// The last known answer survives the failure.
			if n == nil || n.Version != "0.2.1" {
				t.Errorf("notice = %+v, want the stored 0.2.1", n)
			}
			called := 0
			*now = start.Add(Interval + time.Hour)
			srv.hits.Store(0)
			c.Run(context.Background(), 0, func(Notice) { called++ })
			if called != 1 {
				t.Errorf("Run reported %d notices, want 1", called)
			}

			// The failed request counts: no retry within the day.
			*now = start.Add(Interval + 2*time.Hour)
			if _, err := c.Check(context.Background()); err != nil {
				t.Errorf("Check within the day: %v", err)
			}
			if srv.hits.Load() != 1 {
				t.Errorf("%d requests, want 1", srv.hits.Load())
			}
		})
	}
}

func TestCheckOffline(t *testing.T) {
	srv := newServer(t, http.StatusOK, "[]")
	url := srv.URL
	srv.Close()
	c, _ := newChecker(t, "0.2.0", url)
	n, err := c.Check(context.Background())
	if err == nil || n != nil {
		t.Fatalf("Check = %+v, %v", n, err)
	}
	called := false
	c.Run(context.Background(), 0, func(Notice) { called = true })
	if called {
		t.Error("Run reported a notice while offline")
	}
}

func TestCheckCorruptState(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)
	if err := os.MkdirAll(filepath.Dir(c.path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	n, err := c.Check(context.Background())
	if n == nil || n.Version != "0.2.1" {
		t.Fatalf("notice = %+v (err %v)", n, err)
	}
	st, err := c.load()
	if err != nil || st.Latest != "0.2.1" {
		t.Errorf("state after rewrite = %+v, %v", st, err)
	}
}

func TestDismiss(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, now := newChecker(t, "0.2.0", srv.URL)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Dismiss("0.2.1"); err != nil {
		t.Fatal(err)
	}
	if n := c.Notice(); n == nil || !n.Dismissed {
		t.Errorf("Notice() after Dismiss = %+v", n)
	}

	// The next start still has the notice, dismissed.
	next := &Checker{current: c.current, path: c.path, url: c.url, client: c.client, now: c.now}
	if n, err := next.Check(context.Background()); err != nil || n == nil || !n.Dismissed {
		t.Errorf("next start: notice %+v, err %v", n, err)
	}

	// A newer release shows the toast again, and the dismissal survives
	// the request that found it.
	srv2 := newServer(t, http.StatusOK, releases(t, rel("v0.3.0", false, true)))
	*now = start.Add(Interval)
	later := &Checker{current: c.current, path: c.path, url: srv2.URL, client: c.client, now: c.now}
	n, err := later.Check(context.Background())
	if err != nil || n == nil || n.Version != "0.3.0" || n.Dismissed {
		t.Errorf("newer release: notice %+v, err %v", n, err)
	}
	if st, _ := later.load(); st.Dismissed != "0.2.1" {
		t.Errorf("dismissed = %q after the check, want 0.2.1", st.Dismissed)
	}

	if err := c.Dismiss("not a version"); err == nil {
		t.Error("Dismiss accepted a bad version")
	}
}

func TestStateFileMode(t *testing.T) {
	if os.PathSeparator == '\\' {
		t.Skip("Windows has no Unix file modes")
	}
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]os.FileMode{c.path: 0o600, filepath.Dir(c.path): 0o700} {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := fi.Mode().Perm(); got != want {
			t.Errorf("%s mode %o, want %o", path, got, want)
		}
	}
}

func TestRunWaitsAndStopsOnCancel(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.Run(ctx, time.Hour, func(Notice) { t.Error("notice after cancel") })
	if srv.hits.Load() != 0 {
		t.Error("Run made a request after cancel")
	}

	var got Notice
	c.Run(context.Background(), time.Millisecond, func(n Notice) { got = n })
	if got.Version != "0.2.1" {
		t.Errorf("Run found %+v", got)
	}
}
