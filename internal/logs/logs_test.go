package logs

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const waitTimeout = 2 * time.Second

func TestParseLevel(t *testing.T) {
	tests := []struct {
		text string
		want string
	}{
		{"INFO request failed with error", "INFO"},
		{"2026/12/16 [warn] disk almost full", "WARN"},
		{"level=error msg=boom", "ERROR"},
		{"ERR something", "ERROR"},
		{"fatal: not a git repository", "ERROR"},
		{"panic: runtime error", "ERROR"},
		{"CRITICAL failure", "ERROR"},
		{"[crit] x", "ERROR"},
		{"WARNING: deprecated", "WARN"},
		{"Debug: cache miss", "DEBUG"},
		{"trace span=1", "DEBUG"},
		{"error_count=0 ok", ""},
		{"information is not a level", ""},
		{"errors happen", ""},
		{"", ""},
		{"nothing to see", ""},
		{strings.Repeat("x ", 128) + "ERROR late", ""},
		{strings.Repeat("x", 254) + " ERROR", ""},
		{strings.Repeat("x", 250) + " ERROR", "ERROR"},
		{strings.Repeat("x", 251) + " ERRORS", ""},
	}
	for _, tt := range tests {
		if got := ParseLevel(tt.text); got != tt.want {
			t.Errorf("ParseLevel(%.40q) = %q, want %q", tt.text, got, tt.want)
		}
	}
}

func seqs(lines []Line) []uint64 {
	out := []uint64{}
	for _, l := range lines {
		out = append(out, l.Seq)
	}
	return out
}

func lines(from, to uint64) []Line {
	var out []Line
	for i := from; i <= to; i++ {
		out = append(out, Line{Seq: i})
	}
	return out
}

func equalSeqs(a, b []uint64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRing(t *testing.T) {
	tests := []struct {
		name     string
		capacity int
		adds     [][]Line
		n        int
		want     []uint64
		wantLen  int
	}{
		{"empty", 3, nil, 0, []uint64{}, 0},
		{"below capacity", 3, [][]Line{lines(1, 2)}, 0, []uint64{1, 2}, 2},
		{"wraps", 3, [][]Line{lines(1, 2), lines(3, 5)}, 0, []uint64{3, 4, 5}, 3},
		{"one add beyond capacity", 3, [][]Line{lines(1, 7)}, 0, []uint64{5, 6, 7}, 3},
		{"last n after wrap", 3, [][]Line{lines(1, 4)}, 2, []uint64{3, 4}, 3},
		{"n above len", 5, [][]Line{lines(1, 2)}, 9, []uint64{1, 2}, 2},
		{"negative n", 5, [][]Line{lines(1, 2)}, -1, []uint64{1, 2}, 2},
		{"many single adds", 4, [][]Line{lines(1, 1), lines(2, 2), lines(3, 3), lines(4, 4), lines(5, 5), lines(6, 6)}, 3, []uint64{4, 5, 6}, 4},
		{"zero capacity", 0, [][]Line{lines(1, 3)}, 0, []uint64{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := NewRing(tt.capacity)
			for _, a := range tt.adds {
				r.Add(a...)
			}
			if got := seqs(r.Last(tt.n)); !equalSeqs(got, tt.want) {
				t.Fatalf("Last(%d) = %v, want %v", tt.n, got, tt.want)
			}
			if r.Len() != tt.wantLen {
				t.Fatalf("Len = %d, want %d", r.Len(), tt.wantLen)
			}
		})
	}
}

// frame multiplexes payload the way the daemon does for non-TTY containers:
// an 8-byte header with the stream type and the big-endian size.
func frame(stream stdcopy.StdType, payload string) string {
	h := make([]byte, 8)
	h[0] = byte(stream)
	binary.BigEndian.PutUint32(h[4:], uint32(len(payload)))
	return string(h) + payload
}

// fakeAPI serves one log body. With opened set, the body is a pipe whose
// writer is sent on opened for the test to write to; otherwise it is body.
type fakeAPI struct {
	tty        bool
	inspectErr error
	body       string
	opened     chan *io.PipeWriter
	opts       client.ContainerLogsOptions
}

func (f *fakeAPI) ContainerInspect(context.Context, string, client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	if f.inspectErr != nil {
		return client.ContainerInspectResult{}, f.inspectErr
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{Config: &container.Config{Tty: f.tty}}}, nil
}

type pipeBody struct{ *io.PipeReader }

func (f *fakeAPI) ContainerLogs(_ context.Context, _ string, opts client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	f.opts = opts
	if f.opened == nil {
		return io.NopCloser(strings.NewReader(f.body)), nil
	}
	r, w := io.Pipe()
	f.opened <- w
	return pipeBody{r}, nil
}

func newPipeAPI(tty bool) *fakeAPI {
	return &fakeAPI{tty: tty, opened: make(chan *io.PipeWriter, 1)}
}

const ts1 = "2026-12-16T10:00:00.000000001Z"
const ts2 = "2026-12-16T10:00:01.123456789Z"

func collect(t *testing.T, s *Service, ctx context.Context, tail int) ([][]Line, error) {
	t.Helper()
	var batches [][]Line
	err := s.Follow(ctx, "c1", tail, func(b []Line) { batches = append(batches, b) })
	return batches, err
}

func TestFollowNonTTY(t *testing.T) {
	api := &fakeAPI{body: frame(stdcopy.Stdout, ts1+" INFO started\n"+ts1+" plain ") +
		frame(stdcopy.Stdout, "text\n") +
		frame(stdcopy.Stderr, ts2+" ERROR boom\n") +
		frame(stdcopy.Stdout, "no timestamp WARN")}
	s := NewService(api)
	s.flushEvery = time.Hour

	batches, err := collect(t, s, context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	want := []Line{
		{Seq: 1, Stream: "stdout", Time: ts1, Text: "INFO started", Level: "INFO"},
		{Seq: 2, Stream: "stdout", Time: ts1, Text: "plain text"},
		{Seq: 3, Stream: "stderr", Time: ts2, Text: "ERROR boom", Level: "ERROR"},
		{Seq: 4, Stream: "stdout", Text: "no timestamp WARN", Level: "WARN"},
	}
	if len(batches) != 1 {
		t.Fatalf("got %d batches, want one final flush", len(batches))
	}
	assertLines(t, batches[0], want)

	o := api.opts
	if !o.Follow || !o.Timestamps || !o.ShowStdout || !o.ShowStderr || o.Tail != "10" {
		t.Fatalf("options = %+v", o)
	}
}

func TestFollowTailAll(t *testing.T) {
	for _, tail := range []int{0, -5} {
		api := &fakeAPI{}
		if _, err := collect(t, NewService(api), context.Background(), tail); err != nil {
			t.Fatal(err)
		}
		if api.opts.Tail != "all" {
			t.Fatalf("tail %d: Tail = %q, want all", tail, api.opts.Tail)
		}
	}
}

func TestFollowTTY(t *testing.T) {
	// A TTY log is raw; a frame header would show up as text.
	api := &fakeAPI{tty: true, body: ts1 + " hello\r\n" + ts2 + " [warn] progress\r50%\r\n"}
	s := NewService(api)
	s.flushEvery = time.Hour

	batches, err := collect(t, s, context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 {
		t.Fatalf("got %d batches, want 1", len(batches))
	}
	assertLines(t, batches[0], []Line{
		{Seq: 1, Stream: "stdout", Time: ts1, Text: "hello"},
		{Seq: 2, Stream: "stdout", Time: ts2, Text: "[warn] progress\r50%", Level: "WARN"},
	})
}

func TestFollowBatchesBySize(t *testing.T) {
	var b strings.Builder
	for range 1200 {
		b.WriteString(frame(stdcopy.Stdout, ts1+" line\n"))
	}
	s := NewService(&fakeAPI{body: b.String()})
	s.flushEvery = time.Hour

	batches, err := collect(t, s, context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	var sizes []int
	var next uint64 = 1
	for _, batch := range batches {
		sizes = append(sizes, len(batch))
		for _, l := range batch {
			if l.Seq != next {
				t.Fatalf("seq %d, want %d", l.Seq, next)
			}
			next++
		}
	}
	if len(sizes) != 3 || sizes[0] != 500 || sizes[1] != 500 || sizes[2] != 200 {
		t.Fatalf("batch sizes = %v, want [500 500 200]", sizes)
	}
}

func TestFollowBatchesByTimeAndStopsOnCancel(t *testing.T) {
	api := newPipeAPI(false)
	s := NewService(api)
	s.flushEvery = 5 * time.Millisecond

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	batches := make(chan []Line, 16)
	done := make(chan error, 1)
	go func() { done <- s.Follow(ctx, "c1", 0, func(b []Line) { batches <- b }) }()

	w := waitWriter(t, api)
	write(t, w, frame(stdcopy.Stdout, ts1+" one\n"+ts1+" two\n"))
	if b := nextBatch(t, batches); len(b) != 2 || b[0].Seq != 1 || b[1].Seq != 2 {
		t.Fatalf("first batch = %+v", b)
	}
	write(t, w, frame(stdcopy.Stderr, ts1+" three\n"))
	if b := nextBatch(t, batches); len(b) != 1 || b[0].Seq != 3 || b[0].Stream != "stderr" {
		t.Fatalf("second batch = %+v", b)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Follow = %v, want nil on cancel", err)
		}
	case <-time.After(waitTimeout):
		t.Fatal("Follow did not return after cancel")
	}
}

func TestFollowDropsPendingOnCancel(t *testing.T) {
	api := newPipeAPI(false)
	s := NewService(api)
	s.flushEvery = time.Hour

	ctx, cancel := context.WithCancel(context.Background())
	batches := make(chan []Line, 16)
	done := make(chan error, 1)
	go func() { done <- s.Follow(ctx, "c1", 0, func(b []Line) { batches <- b }) }()

	w := waitWriter(t, api)
	write(t, w, frame(stdcopy.Stdout, ts1+" pending\n"))
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("Follow = %v, want nil on cancel", err)
	}
	select {
	case b := <-batches:
		t.Fatalf("emitted %+v after cancel", b)
	default:
	}
}

func TestFollowSplitsLongLines(t *testing.T) {
	long := strings.Repeat("a", maxLine)
	api := &fakeAPI{tty: true, body: long + "b\n" + long + "\nend\n"}
	s := NewService(api)
	s.flushEvery = time.Hour

	batches, err := collect(t, s, context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	got := batches[0]
	if len(got) != 4 {
		t.Fatalf("got %d lines, want 4", len(got))
	}
	if got[0].Text != long || got[1].Text != "b" || got[2].Text != long || got[3].Text != "end" {
		t.Fatalf("lines split wrongly: lengths %d %d %d %d", len(got[0].Text), len(got[1].Text), len(got[2].Text), len(got[3].Text))
	}
}

func TestFollowErrors(t *testing.T) {
	errGone := errors.New("no such container")
	if _, err := collect(t, NewService(&fakeAPI{inspectErr: errGone}), context.Background(), 0); !errors.Is(err, errGone) {
		t.Fatalf("inspect error: got %v", err)
	}
	// Systemerr frames carry daemon errors.
	api := &fakeAPI{body: frame(stdcopy.Stdout, ts1+" ok\n") + frame(stdcopy.Systemerr, "log driver failed")}
	batches, err := collect(t, NewService(api), context.Background(), 0)
	if err == nil {
		t.Fatal("want an error from a broken stream")
	}
	if len(batches) != 1 || len(batches[0]) != 1 {
		t.Fatalf("lines before the error must still be emitted, got %+v", batches)
	}
}

func TestExport(t *testing.T) {
	logText := ts1 + " out one\n" + ts2 + " err one\n" + ts2 + " out two\n"
	tests := []struct {
		name string
		api  *fakeAPI
	}{
		{"non-tty interleaves streams", &fakeAPI{body: frame(stdcopy.Stdout, ts1+" out one\n") +
			frame(stdcopy.Stderr, ts2+" err one\n") +
			frame(stdcopy.Stdout, ts2+" out two\n")}},
		{"tty is copied raw", &fakeAPI{tty: true, body: logText}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := NewService(tt.api).Export(context.Background(), "c1", &buf); err != nil {
				t.Fatal(err)
			}
			if buf.String() != logText {
				t.Fatalf("exported %q, want %q", buf.String(), logText)
			}
			o := tt.api.opts
			if o.Follow || !o.Timestamps || !o.ShowStdout || !o.ShowStderr || o.Tail != "all" {
				t.Fatalf("options = %+v", o)
			}
		})
	}
}

func assertLines(t *testing.T, got, want []Line) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d lines %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("line %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// waitWriter waits until Follow has opened the log.
func waitWriter(t *testing.T, api *fakeAPI) *io.PipeWriter {
	t.Helper()
	select {
	case w := <-api.opened:
		return w
	case <-time.After(waitTimeout):
		t.Fatal("Follow did not open the log")
		return nil
	}
}

func write(t *testing.T, w io.Writer, s string) {
	t.Helper()
	if _, err := io.WriteString(w, s); err != nil {
		t.Fatal(err)
	}
}

func nextBatch(t *testing.T, c <-chan []Line) []Line {
	t.Helper()
	select {
	case b := <-c:
		return b
	case <-time.After(waitTimeout):
		t.Fatal("no batch emitted")
		return nil
	}
}
