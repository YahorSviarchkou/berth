package update

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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
		if got := r.Header.Get("User-Agent"); !strings.HasPrefix(got, "Berth/0.") {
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
		name    string
		current string // "" for 0.2.0
		body    []map[string]any
		want    string // "" for no notice
	}{
		{"newest of several, not first in the list", "", []map[string]any{
			rel("v0.2.1", false, true), rel("v0.10.0", false, true), rel("v0.3.0", false, true),
		}, "0.10.0"},
		{"drafts skipped", "", []map[string]any{
			rel("v0.9.0", true, false), rel("v0.2.2", false, true),
		}, "0.2.2"},
		{"github's prerelease flag ignored", "", []map[string]any{
			rel("v0.2.3", false, false), rel("v0.2.4", false, true),
		}, "0.2.4"},
		{"pre-release tag skipped for a release build", "", []map[string]any{
			rel("v0.3.0-rc.1", false, true), rel("v0.2.1", false, true),
		}, "0.2.1"},
		{"pre-release tag counts for a pre-release build", "0.2.0-rc.1", []map[string]any{
			rel("v0.2.0-rc.2", false, true), rel("v0.1.9", false, true),
		}, "0.2.0-rc.2"},
		{"release counts for a pre-release build", "0.2.0-rc.1", []map[string]any{
			rel("v0.2.0-rc.2", false, true), rel("v0.2.0", false, true),
		}, "0.2.0"},
		{"bad tags skipped", "", []map[string]any{
			rel("v0.9.0-rc_1", false, true), rel("v0.8.0+x!", false, true),
			rel("v0.7.0-"+strings.Repeat("a", 64), false, true), rel("v0.2.6", false, true),
		}, "0.2.6"},
		{"release beats its own pre-release", "", []map[string]any{
			rel("v0.3.0-rc.1", false, true), rel("v0.3.0", false, false),
		}, "0.3.0"},
		{"the running pre-release itself", "0.2.0-rc.1", []map[string]any{
			rel("v0.2.0-rc.1", false, true), rel("v0.1.0", false, true),
		}, ""},
		{"only pre-release tags for a release build", "", []map[string]any{
			rel("v0.3.0-rc.1", false, true), rel("v0.1.0", false, true),
		}, ""},
		{"same version", "", []map[string]any{rel("v0.2.0", false, true)}, ""},
		{"older only", "", []map[string]any{rel("v0.1.0", false, true)}, ""},
		{"tags that are not versions skipped", "", []map[string]any{
			rel("nightly", false, true), rel("v0.2.5", false, true),
		}, "0.2.5"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, http.StatusOK, releases(t, tc.body...))
			current := tc.current
			if current == "" {
				current = "0.2.0"
			}
			c, _ := newChecker(t, current, srv.URL)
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
			c.Run(context.Background(), 0, false, func(Notice) { called = true })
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
			c.Run(context.Background(), 0, false, func(Notice) { called++ })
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
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	closed := newServer(t, http.StatusOK, "[]")
	offline := closed.URL
	closed.Close()

	c, now := newChecker(t, "0.2.0", offline)
	n, err := c.Check(context.Background())
	if err == nil || n != nil {
		t.Fatalf("Check = %+v, %v", n, err)
	}
	if st, err := c.load(); err != nil || !st.LastCheck.IsZero() {
		t.Errorf("offline check wrote lastCheck: %+v, %v", st, err)
	}
	if data, _ := os.ReadFile(c.path); strings.Contains(string(data), "lastCheck") {
		t.Errorf("update.json after an offline check: %s", data)
	}
	called := false
	c.Run(context.Background(), 0, false, func(Notice) { called = true })
	if called {
		t.Error("Run reported a notice while offline")
	}

	// An earlier lastCheck survives an offline start unchanged.
	before := start.Add(-2 * Interval)
	if err := c.save(state{LastCheck: before, Latest: "0.2.1"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := c.Check(context.Background()); n == nil || n.Version != "0.2.1" {
		t.Errorf("offline with a stored answer: notice %+v", n)
	}
	if st, _ := c.load(); !st.LastCheck.Equal(before) {
		t.Errorf("lastCheck = %v, want %v", st.LastCheck, before)
	}

	// Back online the same day, the check runs.
	*now = start.Add(time.Hour)
	c.url = srv.URL
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if srv.hits.Load() != 1 {
		t.Errorf("%d requests once online, want 1", srv.hits.Load())
	}
}

func TestCheckSkipsWhenStateUnwritable(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)
	// A file where the berth folder should be: nothing can be written.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	c.path = filepath.Join(blocker, "berth", stateFile)

	for i := range 3 {
		if _, err := c.Check(context.Background()); err == nil {
			t.Errorf("check %d: no error", i)
		}
	}
	if got := srv.hits.Load(); got != 0 {
		t.Errorf("%d requests without a state file, want 0", got)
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
	c.Run(ctx, time.Hour, false, func(Notice) { t.Error("notice after cancel") })
	if srv.hits.Load() != 0 {
		t.Error("Run made a request after cancel")
	}

	var got Notice
	c.Run(context.Background(), time.Millisecond, false, func(n Notice) { got = n })
	if got.Version != "0.2.1" {
		t.Errorf("Run found %+v", got)
	}
}

func TestRunNoNoticeAfterCancelDuringCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
		_, _ = w.Write([]byte(releases(t, rel("v0.2.1", false, true))))
	}))
	defer srv.Close()
	c, _ := newChecker(t, "0.2.0", srv.URL)
	// With a stored answer, Check returns a notice whatever the request did.
	if err := c.save(state{LastCheck: start.Add(-2 * Interval), Latest: "0.2.1"}); err != nil {
		t.Fatal(err)
	}
	c.Run(ctx, 0, false, func(n Notice) { t.Errorf("found %+v after cancel", n) })
}

func TestRunOneAtATime(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.Run(ctx, time.Hour, false, func(Notice) {})
	}()
	for !c.busy.Load() {
		time.Sleep(time.Millisecond)
	}
	c.Run(context.Background(), 0, false, func(n Notice) { t.Errorf("second Run found %+v", n) })
	cancel()
	<-done
	if srv.hits.Load() != 0 {
		t.Errorf("%d requests while a Run was waiting", srv.hits.Load())
	}
}

func TestRunReportsEachVersionOnce(t *testing.T) {
	body := releases(t, rel("v0.2.1", false, true))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c, now := newChecker(t, "0.2.0", srv.URL)

	var found []string
	run := func() { c.Run(context.Background(), 0, false, func(n Notice) { found = append(found, n.Version) }) }
	run()
	run() // the window shown again within the day
	*now = start.Add(Interval)
	run() // a day later, same release
	body = releases(t, rel("v0.3.0", false, true))
	*now = start.Add(2 * Interval)
	run() // a newer release
	if want := []string{"0.2.1", "0.3.0"}; strings.Join(found, ",") != strings.Join(want, ",") {
		t.Errorf("found %v, want %v", found, want)
	}
}

func TestRunAtStartIgnoresInterval(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.2", false, true)))
	c, now := newChecker(t, "0.2.0", srv.URL)
	// The last check an hour ago found 0.2.1; 0.2.2 came out since.
	if err := c.save(state{LastCheck: start.Add(-time.Hour), Latest: "0.2.1"}); err != nil {
		t.Fatal(err)
	}

	var found []string
	c.Run(context.Background(), 0, true, func(n Notice) { found = append(found, n.Version) })
	if srv.hits.Load() != 1 || strings.Join(found, ",") != "0.2.2" {
		t.Fatalf("start: %d requests, found %v; want 1 request and 0.2.2", srv.hits.Load(), found)
	}
	if st, _ := c.load(); !st.LastCheck.Equal(*now) || st.Latest != "0.2.2" {
		t.Errorf("state after the start check = %+v", st)
	}

	// The window shown again an hour later keeps to the day.
	*now = start.Add(time.Hour)
	c.Run(context.Background(), 0, false, func(n Notice) { found = append(found, n.Version) })
	if srv.hits.Load() != 1 {
		t.Errorf("%d requests after the window was shown, want 1", srv.hits.Load())
	}
	if len(found) != 1 {
		t.Errorf("found %v, want 0.2.2 once", found)
	}
}

func TestRunWhenShownKeepsInterval(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.2", false, true)))
	c, _ := newChecker(t, "0.2.0", srv.URL)
	if err := c.save(state{LastCheck: start.Add(-time.Hour), Latest: "0.2.1"}); err != nil {
		t.Fatal(err)
	}
	var got Notice
	c.Run(context.Background(), 0, false, func(n Notice) { got = n })
	if srv.hits.Load() != 0 {
		t.Errorf("%d requests within the day, want 0", srv.hits.Load())
	}
	if got.Version != "0.2.1" {
		t.Errorf("found %+v, want the stored 0.2.1", got)
	}
}

func TestCheckNowIgnoresIntervalAndShowsDismissed(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.1", false, true)))
	c, now := newChecker(t, "0.2.0", srv.URL)
	if _, err := c.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := c.Dismiss("0.2.1"); err != nil {
		t.Fatal(err)
	}

	*now = start.Add(time.Hour)
	s, err := c.CheckNow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if srv.hits.Load() != 2 {
		t.Errorf("%d requests, want 2: a manual check within the day asks again", srv.hits.Load())
	}
	want := Status{Current: "0.2.0", LastCheck: now.Unix(), Available: &Notice{Version: "0.2.1", URL: HelpURL, Dismissed: true}}
	if s.Current != want.Current || s.LastCheck != want.LastCheck || s.Disabled != "" ||
		s.Available == nil || *s.Available != *want.Available {
		t.Errorf("status = %+v (available %+v), want %+v", s, s.Available, want.Available)
	}
	if st, _ := c.load(); st.Dismissed != "0.2.1" {
		t.Errorf("dismissed = %q, want the dismissal kept for the automatic notice", st.Dismissed)
	}

	// The automatic check does not report what the manual one showed.
	*now = start.Add(Interval + time.Hour)
	c.Run(context.Background(), 0, false, func(n Notice) { t.Errorf("Run found %+v again", n) })
}

func TestCheckNowUpToDate(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v0.2.0", false, true)))
	c, now := newChecker(t, "0.2.0", srv.URL)
	if s := c.Status(); s.LastCheck != 0 || s.Available != nil || s.Disabled != "" {
		t.Errorf("status before any check = %+v", s)
	}
	s, err := c.CheckNow(context.Background())
	if err != nil || s.Available != nil || s.LastCheck != now.Unix() {
		t.Errorf("CheckNow = %+v, %v", s, err)
	}
}

func TestCheckNowOneRequestAtATime(t *testing.T) {
	release := make(chan struct{})
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-release
		_, _ = w.Write([]byte(releases(t, rel("v0.2.1", false, true))))
	}))
	defer srv.Close()
	c, _ := newChecker(t, "0.2.0", srv.URL)

	const callers = 4
	results := make(chan Status, callers)
	errs := make(chan error, callers)
	for range callers {
		go func() {
			s, err := c.CheckNow(context.Background())
			results <- s
			errs <- err
		}()
	}
	// Hold the request until every other caller waits for it.
	for {
		c.flightMu.Lock()
		waiting := c.flight != nil && c.flight.followers == callers-1
		c.flightMu.Unlock()
		if waiting {
			break
		}
		time.Sleep(time.Millisecond)
	}
	close(release)
	for range callers {
		s := <-results
		if err := <-errs; err != nil {
			t.Error(err)
		}
		if s.Available == nil || s.Available.Version != "0.2.1" {
			t.Errorf("a caller got %+v", s)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("%d requests for %d callers, want 1", got, callers)
	}
}

func TestCheckNowDisabled(t *testing.T) {
	srv := newServer(t, http.StatusOK, releases(t, rel("v9.0.0", false, true)))
	for _, tc := range []struct {
		name, version, env string
		noConfig           bool
		want               Disabled
	}{
		{"dev build", "dev", "", false, DisabledDev},
		{"dev build with the opt-out", "dev", "1", false, DisabledDev},
		{"opt-out", "0.2.0", "1", false, DisabledEnv},
		{"no config folder", "0.2.0", "", true, DisabledNoConfig},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newChecker(t, tc.version, srv.URL)
			t.Setenv(DisableEnv, tc.env)
			if tc.noConfig {
				c.path = ""
			}
			want := Status{Current: tc.version, Disabled: tc.want}
			if s := c.Status(); s != want {
				t.Errorf("Status = %+v, want %+v", s, want)
			}
			s, err := c.CheckNow(context.Background())
			if s != want || err != nil {
				t.Errorf("CheckNow = %+v, %v; want %+v", s, err, want)
			}
			called := false
			c.Run(context.Background(), 0, true, func(Notice) { called = true })
			if called {
				t.Error("Run at start reported a notice")
			}
		})
	}
	if got := srv.hits.Load(); got != 0 {
		t.Errorf("%d requests while disabled", got)
	}
}

func TestCheckNowFailures(t *testing.T) {
	closed := newServer(t, http.StatusOK, "[]")
	offline := closed.URL
	closed.Close()
	limited := newServer(t, http.StatusForbidden, `{"message":"API rate limit exceeded"}`)
	before := start.Add(-2 * time.Hour)

	t.Run("offline keeps the last check", func(t *testing.T) {
		c, _ := newChecker(t, "0.2.0", offline)
		if err := c.save(state{LastCheck: before, Latest: "0.2.1"}); err != nil {
			t.Fatal(err)
		}
		s, err := c.CheckNow(context.Background())
		if !errors.Is(err, ErrUnreachable) {
			t.Errorf("err = %v, want ErrUnreachable", err)
		}
		if s.LastCheck != before.Unix() || s.Available == nil || s.Available.Version != "0.2.1" {
			t.Errorf("status = %+v, want the earlier check and its 0.2.1", s)
		}
	})
	t.Run("an error status counts as the check", func(t *testing.T) {
		c, now := newChecker(t, "0.2.0", limited.URL)
		s, err := c.CheckNow(context.Background())
		if !errors.Is(err, ErrBadAnswer) {
			t.Errorf("err = %v, want ErrBadAnswer", err)
		}
		if s.LastCheck != now.Unix() {
			t.Errorf("lastCheck = %d, want %d", s.LastCheck, now.Unix())
		}
	})
	t.Run("no state file, no request", func(t *testing.T) {
		c, _ := newChecker(t, "0.2.0", limited.URL)
		blocker := filepath.Join(t.TempDir(), "blocker")
		if err := os.WriteFile(blocker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		c.path = filepath.Join(blocker, "berth", stateFile)
		hits := limited.hits.Load()
		if _, err := c.CheckNow(context.Background()); !errors.Is(err, ErrNotSaved) {
			t.Errorf("err = %v, want ErrNotSaved", err)
		}
		if limited.hits.Load() != hits {
			t.Error("a request without a state file")
		}
	})
}
