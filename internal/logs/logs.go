// Package logs streams and exports container logs.
package logs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"
)

// MaxTail is the most lines Follow reads back from the log: a tail of zero
// or below ("All" in the logs view) or above it reads MaxTail lines, so a
// chatty container cannot fill the memory of the view. The view keeps the
// same number of lines and its All option passes it.
const MaxTail = 100_000

const (
	// levelScan is how far into a line ParseLevel looks for a level.
	levelScan = 256
	// maxLine is the longest line kept whole; longer ones are split.
	maxLine = 1 << 20

	defaultFlushEvery = 100 * time.Millisecond
	defaultBatchSize  = 500
)

// errStopped ends the copy of a log stream once Follow no longer reads it.
var errStopped = errors.New("log stream stopped")

// Line is one log line. Seq grows by one per line of a stream, so the
// frontend can key and order lines.
type Line struct {
	Seq uint64 `json:"seq"`
	// Stream is "stdout" or "stderr".
	Stream string `json:"stream"`
	// Time is the Docker timestamp in RFC 3339 with nanoseconds.
	Time string `json:"time"`
	Text string `json:"text"`
	// Level is the level found by ParseLevel, empty when none.
	Level string `json:"level"`
}

var levels = map[string]string{
	"ERROR": "ERROR", "ERR": "ERROR", "FATAL": "ERROR", "PANIC": "ERROR", "CRITICAL": "ERROR", "CRIT": "ERROR",
	"WARN": "WARN", "WARNING": "WARN",
	"INFO":  "INFO",
	"DEBUG": "DEBUG", "TRACE": "DEBUG",
}

// ParseLevel finds the log level of a line of text: "ERROR", "WARN", "INFO"
// or "DEBUG", or "" when there is none. It takes the first level word, in
// any case, that lies within the first 256 bytes, so "INFO request failed
// with error" is INFO. Aliases such as FATAL or WARNING map to the four.
func ParseLevel(text string) string {
	for i := 0; i < len(text) && i < levelScan; {
		if !isWordByte(text[i]) {
			i++
			continue
		}
		start := i
		for i < len(text) && isWordByte(text[i]) {
			i++
		}
		if i > levelScan {
			break
		}
		if w := text[start:i]; len(w) <= len("CRITICAL") {
			if l, ok := levels[strings.ToUpper(w)]; ok {
				return l
			}
		}
	}
	return ""
}

func isWordByte(b byte) bool {
	return b == '_' || '0' <= b && b <= '9' || 'a' <= b && b <= 'z' || 'A' <= b && b <= 'Z'
}

// parseLine splits the timestamp Docker puts in front of a line with
// timestamps=true from the text. The time is zero when there is none.
func parseLine(stream string, raw []byte) (Line, time.Time) {
	raw = bytes.TrimSuffix(raw, []byte("\r"))
	l := Line{Stream: stream, Text: string(raw)}
	var at time.Time
	if ts, text, ok := strings.Cut(l.Text, " "); ok {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			l.Time, l.Text, at = ts, text, t
		}
	}
	l.Level = ParseLevel(l.Text)
	return l, at
}

// API is the subset of *client.Client that Service uses; tests pass a fake.
type API interface {
	ContainerInspect(ctx context.Context, containerID string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
	ContainerLogs(ctx context.Context, containerID string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error)
}

var _ API = (*client.Client)(nil)

// Service follows and exports container logs, of one container or of a whole
// compose project.
type Service struct {
	api API

	// followed are the running FollowProject calls, which Observe feeds.
	mu       sync.Mutex
	followed map[*follower]struct{}

	// Unexported so tests can make batching deterministic.
	flushEvery time.Duration
	batchSize  int
}

// NewService returns a Service that reads logs through api.
func NewService(api API) *Service {
	return &Service{
		api:        api,
		followed:   make(map[*follower]struct{}),
		flushEvery: defaultFlushEvery,
		batchSize:  defaultBatchSize,
	}
}

// hasTTY inspects the container, because a TTY container's log is a raw
// stream while any other is multiplexed.
func (s *Service) hasTTY(ctx context.Context, id string) (bool, error) {
	ins, err := s.api.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
	if err != nil {
		return false, fmt.Errorf("inspect container %s: %w", id, err)
	}
	return ins.Container.Config != nil && ins.Container.Config.Tty, nil
}

// openLog opens the log of container id with both streams and timestamps.
func (s *Service) openLog(ctx context.Context, id string, opts client.ContainerLogsOptions) (io.ReadCloser, error) {
	opts.ShowStdout, opts.ShowStderr, opts.Timestamps = true, true, true
	rc, err := s.api.ContainerLogs(ctx, id, opts)
	if err != nil {
		return nil, fmt.Errorf("read logs of %s: %w", id, err)
	}
	return rc, nil
}

func (s *Service) open(ctx context.Context, id string, opts client.ContainerLogsOptions) (io.ReadCloser, bool, error) {
	tty, err := s.hasTTY(ctx, id)
	if err != nil {
		return nil, false, err
	}
	rc, err := s.openLog(ctx, id, opts)
	return rc, tty, err
}

// Follow passes the last tail lines of container id (MaxTail when tail is
// zero or below, or above MaxTail) to emit, then new lines as they arrive,
// until ctx is cancelled or the log ends; both return nil. Lines go out in
// batches, at most every 100 ms or every 500 lines, never empty; lines
// still pending when ctx is cancelled are dropped.
func (s *Service) Follow(ctx context.Context, id string, tail int, emit func([]Line)) error {
	if tail <= 0 || tail > MaxTail {
		tail = MaxTail
	}
	rc, tty, err := s.open(ctx, id, client.ContainerLogsOptions{Follow: true, Tail: strconv.Itoa(tail)})
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	lines := make(chan Line, 64)
	readErr := make(chan error, 1)
	go func() {
		defer close(lines)
		readErr <- copyLines(rc, tty, maxLine, func(l Line, _ time.Time) bool {
			select {
			case lines <- l:
				return true
			case <-ctx.Done():
				return false
			}
		})
	}()
	defer func() {
		// Closing the body unblocks a pending read so the goroutine ends.
		_ = rc.Close()
		for range lines {
		}
	}()

	var (
		batch  []Line
		seq    uint64
		timer  *time.Timer
		timerC <-chan time.Time
	)
	flush := func() {
		if timer != nil {
			timer.Stop()
			timer, timerC = nil, nil
		}
		if len(batch) > 0 {
			emit(batch)
			batch = nil
		}
	}
	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return nil
		case l, ok := <-lines:
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				flush()
				if err := <-readErr; err != nil {
					return fmt.Errorf("read logs of %s: %w", id, err)
				}
				return nil
			}
			seq++
			l.Seq = seq
			batch = append(batch, l)
			if len(batch) >= s.batchSize {
				flush()
			} else if timer == nil {
				timer = time.NewTimer(s.flushEvery)
				timerC = timer.C
			}
		case <-timerC:
			flush()
		}
	}
}

// copyLines splits the log stream into lines of at most limit bytes and
// passes them with their time to send, in arrival order, until the stream
// ends or send returns false. The rest of a line that was split has no time.
func copyLines(r io.Reader, tty bool, limit int, send func(Line, time.Time) bool) error {
	out := &splitter{stream: "stdout", limit: limit, send: send}
	errw := &splitter{stream: "stderr", limit: limit, send: send}
	var err error
	if tty {
		_, err = io.Copy(out, r)
	} else {
		_, err = stdcopy.StdCopy(out, errw, r)
	}
	if err == nil {
		err = out.flush()
	}
	if err == nil {
		err = errw.flush()
	}
	if errors.Is(err, errStopped) {
		return nil
	}
	return err
}

// splitter is an io.Writer that cuts what it gets into lines of one stream.
type splitter struct {
	stream string
	limit  int
	send   func(Line, time.Time) bool
	buf    []byte
	// cut is set after a line was split at limit, so a newline right
	// after the split does not add an empty line.
	cut bool
}

func (s *splitter) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		if s.cut {
			s.cut = false
			if p[0] == '\n' {
				p = p[1:]
				continue
			}
		}
		end := bytes.IndexByte(p, '\n')
		newline := end >= 0
		if !newline {
			end = len(p)
		}
		take := min(end, s.limit-len(s.buf))
		s.buf = append(s.buf, p[:take]...)
		p = p[take:]
		switch {
		case newline && take == end:
			p = p[1:]
		case len(s.buf) < s.limit:
			continue // no newline yet: keep the partial line
		default:
			s.cut = true
		}
		if err := s.line(); err != nil {
			return 0, err
		}
	}
	return n, nil
}

func (s *splitter) line() error {
	l, at := parseLine(s.stream, s.buf)
	s.buf = s.buf[:0]
	if !s.send(l, at) {
		return errStopped
	}
	return nil
}

// flush sends a last line that had no newline.
func (s *splitter) flush() error {
	if len(s.buf) == 0 {
		return nil
	}
	return s.line()
}

// Export writes the whole log of container id to w as `docker logs -t`
// prints it, stdout and stderr interleaved in arrival order. It reads the
// log again from Docker rather than from the lines the view holds.
func (s *Service) Export(ctx context.Context, id string, w io.Writer) error {
	rc, tty, err := s.open(ctx, id, client.ContainerLogsOptions{Tail: "all"})
	if err != nil {
		return err
	}
	defer rc.Close()
	if tty {
		_, err = io.Copy(w, rc)
	} else {
		_, err = stdcopy.StdCopy(w, w, rc)
	}
	if err != nil {
		return fmt.Errorf("export logs of %s: %w", id, err)
	}
	return nil
}
