// Package update asks GitHub, at most once a day, whether a newer Berth
// release exists. It is the only network call Berth makes.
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
	// Interval is the least time between two requests to GitHub.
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
	// reported is the version Run last passed to found, so a later Run in
	// the same session does not report it again.
	reported string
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
// a config dir to keep the state in, and no opt-out in DisableEnv.
func (c *Checker) Enabled() bool {
	if _, ok := parseVersion(c.current); !ok || c.path == "" {
		return false
	}
	v := os.Getenv(DisableEnv)
	return v == "" || v == "0"
}

// Run waits delay, so the check never competes with startup or with the
// resync after showing the window, then checks once and calls found when a
// newer release exists that this Checker has not reported yet. A Run that
// starts while another is waiting or checking returns at once, and found is
// never called after ctx ends. Failures are logged at debug level only:
// being offline is not worth a word to the user.
func (c *Checker) Run(ctx context.Context, delay time.Duration, found func(Notice)) {
	if !c.Enabled() || !c.busy.CompareAndSwap(false, true) {
		return
	}
	defer c.busy.Store(false)
	select {
	case <-ctx.Done():
		return
	case <-time.After(delay):
	}
	n, err := c.Check(ctx)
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
// request, so a rate limit or an outage at GitHub is not retried on every
// start. When no answer came at all (offline, DNS, timeout), the previous
// lastCheck is put back, so an offline start does not use up the day. The
// last known answer stays in use either way; the error says what failed.
func (c *Checker) Check(ctx context.Context) (*Notice, error) {
	if !c.Enabled() {
		return nil, nil
	}
	now := c.now()

	c.mu.Lock()
	st, loadErr := c.load()
	// A last check in the future means the clock moved back: check now.
	if loadErr == nil && !st.LastCheck.After(now) && now.Sub(st.LastCheck) < Interval {
		defer c.mu.Unlock()
		return c.rememberLocked(st), nil
	}
	prev := st.LastCheck
	st.LastCheck = now
	if err := c.save(st); err != nil {
		defer c.mu.Unlock()
		return c.rememberLocked(st), errors.Join(loadErr, fmt.Errorf("skip the update check: %w", err))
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
		return "", false, fmt.Errorf("list releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", true, fmt.Errorf("list releases: %s", resp.Status)
	}
	var releases []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&releases); err != nil {
		return "", true, fmt.Errorf("list releases: %w", err)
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
		return "", true, errors.New("list releases: no release with a version tag")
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
