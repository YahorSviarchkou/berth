// Package update asks GitHub whether a newer Berth release exists: once at
// startup, at most once a day when the window is shown again, and when the
// user asks. It is the only network call Berth makes.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ReleasesURL lists the newest releases; one page is enough, since
	// GitHub returns them newest first.
	ReleasesURL = "https://api.github.com/repos/YahorSviarchkou/berth/releases?per_page=10"
	// HelpURL is the site's install section, which says how to update for
	// each install method.
	HelpURL = "https://yahorsviarchkou.github.io/berth/#install"
	// DisableEnv turns the check off when set to anything but "" or "0".
	DisableEnv = "BERTH_NO_UPDATE_CHECK"
	// Interval is the least time between two automatic requests to GitHub
	// after the one at startup.
	Interval = 24 * time.Hour

	requestTimeout = 5 * time.Second
	maxBody        = 1 << 20
	stateFile      = "update.json"
)

// Notice is a release newer than the running Berth: the payload of the
// update:available event. URL says how to update. Dismissed is true once
// the user has hidden the startup toast for this version.
type Notice struct {
	Version   string `json:"version"`
	URL       string `json:"url"`
	Dismissed bool   `json:"dismissed"`
}

// Disabled says why this build makes no update check; empty when it does.
type Disabled string

const (
	// DisabledDev is a development build, whose version is not a release.
	DisabledDev Disabled = "dev"
	// DisabledEnv is a build started with DisableEnv set.
	DisabledEnv Disabled = "env"
	// DisabledNoConfig is a system without a config folder for update.json.
	DisabledNoConfig Disabled = "no-config"
)

// Status is what the status bar's version popover shows. LastCheck is when
// Berth last asked GitHub and got an answer, or is asking now, in Unix
// seconds; 0 before the first.
// Available is the newer release, dismissed or not: the dismissal only
// silences the automatic notice.
type Status struct {
	Current   string   `json:"current"`
	LastCheck int64    `json:"lastCheck"`
	Available *Notice  `json:"available"`
	Disabled  Disabled `json:"disabled"`
}

// state is update.json. Latest is the newest release the last successful
// request found, kept so that starts within Interval need no request.
type state struct {
	LastCheck time.Time `json:"lastCheck,omitzero"`
	Latest    string    `json:"latest,omitempty"`
	Dismissed string    `json:"dismissed,omitempty"`
}

// Checker compares the running version with the newest release on GitHub
// and remembers the answer and the dismissed version in update.json.
type Checker struct {
	current string
	path    string
	url     string
	client  *http.Client
	now     func() time.Time

	// busy keeps a second Run from starting while one waits or checks.
	busy atomic.Bool

	// mu guards notice, reported and every read-modify-write of the state
	// file.
	mu     sync.Mutex
	notice *Notice
	// reported is the version Run last passed to found, or a manual check
	// last showed, so a later Run in the same session does not report it
	// again.
	reported string

	// flightMu guards flight, the forced check in progress that every
	// other forced check waits for instead of asking GitHub again.
	flightMu sync.Mutex
	flight   *flight
}

// flight is one forced check; done closes once n and err are set.
// followers counts the checks waiting for it.
type flight struct {
	done      chan struct{}
	n         *Notice
	err       error
	followers int
}

// New returns a Checker for the running version, keeping its state in
// <user config dir>/berth/update.json. Without a config dir it never
// checks, since it could not keep to one request a day.
func New(current string) *Checker {
	c := &Checker{
		current: current,
		url:     ReleasesURL,
		client:  &http.Client{Timeout: requestTimeout},
		now:     time.Now,
	}
	if dir, err := os.UserConfigDir(); err == nil {
		c.path = filepath.Join(dir, "berth", stateFile)
	}
	return c
}

// Enabled reports whether this build checks for updates: not a dev build,
// no opt-out in DisableEnv, and a config dir to keep the state in.
func (c *Checker) Enabled() bool {
	return c.disabled() == ""
}

func (c *Checker) disabled() Disabled {
	if _, ok := parseVersion(c.current); !ok {
		return DisabledDev
	}
	if v := os.Getenv(DisableEnv); v != "" && v != "0" {
		return DisabledEnv
	}
	if c.path == "" {
		return DisabledNoConfig
	}
	return ""
}

// Run waits delay, so the check never competes with startup or with the
// resync after showing the window, then checks once and calls found when a
// newer release exists that this Checker has not reported yet. With force
// it asks GitHub whatever the time since the last request, as at startup;
// without, only once Interval has passed. A Run that starts while another
// is waiting or checking returns at once, and found is never called after
// ctx ends. Failures are logged at debug level only: being offline is not
// worth a word to the user.
func (c *Checker) Run(ctx context.Context, delay time.Duration, force bool, found func(Notice)) {
	if !c.Enabled() || !c.busy.CompareAndSwap(false, true) {
		return
	}
	defer c.busy.Store(false)
	select {
	case <-ctx.Done():
		return
	case <-time.After(delay):
	}
	var n *Notice
	var err error
	if force {
		n, err = c.shared(ctx)
	} else {
		n, err = c.Check(ctx)
	}
	if err != nil {
		slog.Debug("update check", "err", err)
	}
	if n == nil || ctx.Err() != nil {
		return
	}
	c.mu.Lock()
	seen := c.reported == n.Version
	c.reported = n.Version
	c.mu.Unlock()
	if !seen {
		found(*n)
	}
}

// Check returns the newer release, or nil when Berth is up to date or the
// check is disabled. It asks GitHub only when the last request is older
// than Interval and otherwise answers from update.json.
//
// The attempt is written to update.json before the request, and the
// request is skipped when that write fails: without the file there is no
// way to keep to one request a day. Any HTTP answer counts as the day's
// request, so a rate limit or an outage at GitHub is not retried each time
// the window is shown. When no answer came at all (offline, DNS, timeout),
// the previous lastCheck is put back, so an offline check does not use up
// the day. The last known answer stays in use either way; the error says
// what failed.
func (c *Checker) Check(ctx context.Context) (*Notice, error) {
	return c.check(ctx, false)
}

// check is Check that, with force, asks GitHub whatever the time since the
// last request.
func (c *Checker) check(ctx context.Context, force bool) (*Notice, error) {
	if !c.Enabled() {
		return nil, nil
	}
	now := c.now()

	c.mu.Lock()
	st, loadErr := c.load()
	// A last check in the future means the clock moved back: check now.
	if !force && loadErr == nil && !st.LastCheck.After(now) && now.Sub(st.LastCheck) < Interval {
		defer c.mu.Unlock()
		return c.rememberLocked(st), nil
	}
	prev := st.LastCheck
	st.LastCheck = now
	if err := c.save(st); err != nil {
		defer c.mu.Unlock()
		return c.rememberLocked(st), errors.Join(loadErr, fmt.Errorf("%w: %w", ErrNotSaved, err))
	}
	c.mu.Unlock()

	latest, answered, fetchErr := c.fetch(ctx)

	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := c.load()
	if err != nil {
		st = state{LastCheck: now}
	}
	var saveErr error
	switch {
	case fetchErr == nil:
		st.Latest = latest
		saveErr = c.save(st)
	case !answered && st.LastCheck.Equal(now):
		st.LastCheck = prev
		saveErr = c.save(st)
	}
	return c.rememberLocked(st), errors.Join(loadErr, err, fetchErr, saveErr)
}

// shared runs a forced check, or waits for the one in progress and returns
// its result, so a double click or the tray and the status bar at once
// make one request.
func (c *Checker) shared(ctx context.Context) (*Notice, error) {
	c.flightMu.Lock()
	if f := c.flight; f != nil {
		f.followers++
		c.flightMu.Unlock()
		select {
		case <-f.done:
			return copyNotice(f.n), f.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	f := &flight{done: make(chan struct{})}
	c.flight = f
	c.flightMu.Unlock()

	f.n, f.err = c.check(ctx, true)

	c.flightMu.Lock()
	c.flight = nil
	c.flightMu.Unlock()
	close(f.done)
	return copyNotice(f.n), f.err
}

// CheckNow asks GitHub at once, whatever the time since the last request,
// for the user who chose Check for updates, and returns the Status the
// popover shows. It reports a newer release even when its toast was
// dismissed. A check already in progress is waited for, not repeated. A
// failure returns ErrNotSaved, ErrUnreachable or ErrBadAnswer, wrapped
// with the details.
func (c *Checker) CheckNow(ctx context.Context) (Status, error) {
	if !c.Enabled() {
		return c.Status(), nil
	}
	n, err := c.shared(ctx)
	if err != nil {
		slog.Debug("update check", "err", err)
	}
	if n != nil {
		c.mu.Lock()
		c.reported = n.Version
		c.mu.Unlock()
	}
	return c.Status(), userError(err)
}

// Status returns the running version and what update.json knows, without
// asking GitHub.
func (c *Checker) Status() Status {
	s := Status{Current: c.current, Disabled: c.disabled()}
	if s.Disabled != "" {
		return s
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := c.load()
	if err != nil {
		return s
	}
	if !st.LastCheck.IsZero() {
		s.LastCheck = st.LastCheck.Unix()
	}
	s.Available = c.rememberLocked(st)
	return s
}

// The ways a manual check fails, each with its own sentence in the UI (the
// codes in errors.go).
var (
	// ErrNotSaved means update.json could not be written, so no request
	// was made.
	ErrNotSaved = errors.New("could not save update.json, so the update check was skipped")
	// ErrUnreachable means GitHub did not answer at all (offline, DNS,
	// timeout).
	ErrUnreachable = errors.New("could not reach GitHub")
	// ErrBadAnswer means GitHub answered with an error status or a body
	// that lists no release.
	ErrBadAnswer = errors.New("GitHub did not answer as expected")
)

// userError keeps of a failed check the error the popover shows. A state
// file that could not be read but was written again is no failure of the
// check.
func userError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotSaved), errors.Is(err, ErrUnreachable), errors.Is(err, ErrBadAnswer):
		return err
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	return nil
}

func copyNotice(n *Notice) *Notice {
	if n == nil {
		return nil
	}
	cp := *n
	return &cp
}

// Notice returns the result of the last Check, nil before it or when no
// newer release exists, so a UI that starts late still finds it.
func (c *Checker) Notice() *Notice {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.notice == nil {
		return nil
	}
	n := *c.notice
	return &n
}

// Dismiss remembers that the user hid the startup toast for version, so
// later starts show only the footer chip until a newer release appears.
func (c *Checker) Dismiss(version string) error {
	if _, ok := parseVersion(version); !ok {
		return fmt.Errorf("dismiss update: %q is not a version", version)
	}
	if c.path == "" {
		return errors.New("dismiss update: no config folder to remember it in")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	st, err := c.load()
	if err != nil {
		// A broken file only held throttle data; start over.
		st = state{}
	}
	st.Dismissed = version
	if err := c.save(st); err != nil {
		return err
	}
	if c.notice != nil && c.notice.Version == version {
		c.notice.Dismissed = true
	}
	return nil
}

func (c *Checker) rememberLocked(st state) *Notice {
	c.notice = nil
	cur, ok := parseVersion(c.current)
	latest, ok2 := parseVersion(st.Latest)
	if !ok || !ok2 || compareVersions(latest, cur) <= 0 {
		return nil
	}
	c.notice = &Notice{Version: st.Latest, URL: HelpURL, Dismissed: st.Dismissed == st.Latest}
	n := *c.notice
	return &n
}

type release struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
}

// fetch returns the highest version among the listed releases, and
// whether GitHub answered at all, so Check can tell an HTTP error from no
// connection.
//
// Which releases count: drafts never. GitHub's prerelease flag is ignored,
// because every Berth release so far is published as a preview with a
// plain X.Y.Z tag. A semver pre-release tag (1.1.0-rc.1) counts only when
// the running version is a pre-release itself, so release builds are never
// offered a release candidate. Tags that are not versions are skipped.
func (c *Checker) fetch(ctx context.Context) (latest string, answered bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return "", false, fmt.Errorf("list releases: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Berth/"+c.current)
	resp, err := c.client.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("list releases: %w: %w", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", true, fmt.Errorf("list releases: %w: %s", ErrBadAnswer, resp.Status)
	}
	var releases []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&releases); err != nil {
		return "", true, fmt.Errorf("list releases: %w: %w", ErrBadAnswer, err)
	}
	cur, _ := parseVersion(c.current)
	var best semver
	found := false
	for _, r := range releases {
		if r.Draft {
			continue
		}
		v, ok := parseVersion(r.TagName)
		if !ok || len(v.pre) > 0 && len(cur.pre) == 0 {
			continue
		}
		if !found || compareVersions(v, best) > 0 {
			best, found = v, true
		}
	}
	if !found {
		return "", true, fmt.Errorf("list releases: %w: no release with a version tag", ErrBadAnswer)
	}
	return best.String(), true, nil
}

func (c *Checker) load() (state, error) {
	var st state
	data, err := os.ReadFile(c.path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("read %s: %w", c.path, err)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return state{}, fmt.Errorf("read %s: %w", c.path, err)
	}
	return st, nil
}

// save writes the state to a temporary file and renames it over the old
// one, so a crash never leaves half a file behind.
func (c *Checker) save(st state) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	dir := filepath.Dir(c.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	// CreateTemp makes the file 0600.
	tmp, err := os.CreateTemp(dir, stateFile+".*.tmp")
	if err != nil {
		return fmt.Errorf("save update state: %w", err)
	}
	_, werr := tmp.Write(append(data, '\n'))
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("save update state: %w", err)
	}
	if err := os.Rename(tmp.Name(), c.path); err != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("save update state: %w", err)
	}
	return nil
}
