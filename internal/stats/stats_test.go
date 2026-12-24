package stats

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const waitTimeout = 2 * time.Second

func TestFromResponse(t *testing.T) {
	read := time.Date(2026, 12, 16, 10, 0, 1, 500, time.UTC)
	tests := []struct {
		name string
		json string
		want Sample
	}{
		{
			name: "cgroup v2 with networks and block io",
			json: `{
				"read": "2026-12-16T10:00:01.0000005Z",
				"cpu_stats": {"cpu_usage": {"total_usage": 400}, "system_cpu_usage": 2000, "online_cpus": 2},
				"precpu_stats": {"cpu_usage": {"total_usage": 200}, "system_cpu_usage": 1000, "online_cpus": 2},
				"memory_stats": {"usage": 1000, "limit": 4000, "stats": {"inactive_file": 200}},
				"networks": {"eth0": {"rx_bytes": 10, "tx_bytes": 20}, "eth1": {"rx_bytes": 5, "tx_bytes": 7}},
				"blkio_stats": {"io_service_bytes_recursive": [
					{"major": 8, "minor": 0, "op": "read", "value": 100},
					{"major": 8, "minor": 0, "op": "write", "value": 50},
					{"major": 8, "minor": 16, "op": "Read", "value": 1},
					{"major": 8, "minor": 16, "op": "Sync", "value": 999}
				]}
			}`,
			want: Sample{
				ID: "c1", CPUPercent: 40, OnlineCPUs: 2,
				MemUsage: 800, MemLimit: 4000, MemPercent: 20,
				NetRx: 15, NetTx: 27, BlockRead: 101, BlockWrite: 50,
				Time: read,
			},
		},
		{
			name: "cgroup v1 counts cpus from percpu and uses total_inactive_file",
			json: `{
				"read": "2026-12-16T10:00:01.0000005Z",
				"cpu_stats": {"cpu_usage": {"total_usage": 300, "percpu_usage": [1, 2, 3, 4]}, "system_cpu_usage": 1000},
				"precpu_stats": {"cpu_usage": {"total_usage": 100}, "system_cpu_usage": 500},
				"memory_stats": {"usage": 1000, "limit": 2000, "stats": {"total_inactive_file": 500, "inactive_file": 900}},
				"blkio_stats": {"io_service_bytes_recursive": [{"op": "Write", "value": 7}]}
			}`,
			want: Sample{
				ID: "c1", CPUPercent: 160, OnlineCPUs: 4,
				MemUsage: 500, MemLimit: 2000, MemPercent: 25,
				BlockWrite: 7, Time: read,
			},
		},
		{
			name: "no previous sample gives zero cpu",
			json: `{
				"read": "2026-12-16T10:00:01.0000005Z",
				"cpu_stats": {"cpu_usage": {"total_usage": 300}, "system_cpu_usage": 1000, "online_cpus": 8},
				"memory_stats": {"usage": 100}
			}`,
			want: Sample{ID: "c1", OnlineCPUs: 8, MemUsage: 100, Time: read},
		},
		{
			name: "non-positive deltas give zero cpu, inactive above usage gives zero memory",
			json: `{
				"read": "2026-12-16T10:00:01.0000005Z",
				"cpu_stats": {"cpu_usage": {"total_usage": 300}, "system_cpu_usage": 1000, "online_cpus": 1},
				"precpu_stats": {"cpu_usage": {"total_usage": 300}, "system_cpu_usage": 1200},
				"memory_stats": {"usage": 100, "limit": 1000, "stats": {"inactive_file": 150}}
			}`,
			want: Sample{ID: "c1", OnlineCPUs: 1, MemLimit: 1000, Time: read},
		},
		{
			name: "stopped container",
			json: `{"read": "2026-12-16T10:00:01.0000005Z"}`,
			want: Sample{ID: "c1", Time: read},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var r container.StatsResponse
			if err := json.Unmarshal([]byte(tt.json), &r); err != nil {
				t.Fatal(err)
			}
			got := fromResponse("c1", r)
			if !got.Time.Equal(tt.want.Time) {
				t.Fatalf("time = %v, want %v", got.Time, tt.want.Time)
			}
			got.Time = tt.want.Time
			if got != tt.want {
				t.Fatalf("sample = %+v\nwant     %+v", got, tt.want)
			}
		})
	}
}

// statsJSON is a sample whose memory usage identifies the container.
func statsJSON(mem uint64) string {
	b, _ := json.Marshal(container.StatsResponse{MemoryStats: container.MemoryStats{Usage: mem}})
	return string(b)
}

type body struct {
	io.Reader
	closed *atomic.Int32
}

func (b body) Close() error {
	b.closed.Add(1)
	return nil
}

// fakeAPI answers ContainerStats with canned bodies. When gate is set,
// every call reports itself on started and waits for gate to close.
type fakeAPI struct {
	bodies map[string]string
	errs   map[string]error
	// hosts are the host configs ContainerInspect answers with; onInspect
	// runs during each call.
	hosts       map[string]*container.HostConfig
	inspectErrs map[string]error
	onInspect   func()

	gate    chan struct{}
	started chan string
	// hang are the containers whose request never answers.
	hang map[string]bool

	mu       sync.Mutex
	calls    int
	inspects map[string]int
	inFlight int
	maxIn    int
	opts     []client.ContainerStatsOptions
	closed   atomic.Int32
}

func (f *fakeAPI) ContainerStats(ctx context.Context, id string, opts client.ContainerStatsOptions) (client.ContainerStatsResult, error) {
	f.mu.Lock()
	f.calls++
	f.inFlight++
	f.maxIn = max(f.maxIn, f.inFlight)
	f.opts = append(f.opts, opts)
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.inFlight--
		f.mu.Unlock()
	}()

	if f.gate != nil {
		f.started <- id
		select {
		case <-f.gate:
		case <-ctx.Done():
			return client.ContainerStatsResult{}, ctx.Err()
		}
	}
	if f.hang[id] {
		<-ctx.Done()
		return client.ContainerStatsResult{}, ctx.Err()
	}
	if err := f.errs[id]; err != nil {
		return client.ContainerStatsResult{}, err
	}
	b, ok := f.bodies[id]
	if !ok {
		return client.ContainerStatsResult{}, errors.New("no such container")
	}
	return client.ContainerStatsResult{Body: body{strings.NewReader(b), &f.closed}}, nil
}

func (f *fakeAPI) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	if f.inspects == nil {
		f.inspects = make(map[string]int)
	}
	f.inspects[id]++
	f.mu.Unlock()
	hc := f.hosts[id]
	if f.onInspect != nil {
		f.onInspect()
	}
	if err := f.inspectErrs[id]; err != nil {
		return client.ContainerInspectResult{}, err
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{HostConfig: hc}}, nil
}

func memUsages(samples []Sample) []uint64 {
	var out []uint64
	for _, s := range samples {
		out = append(out, s.MemUsage)
	}
	return out
}

func TestOnceKeepsOrderAndSkipsFailures(t *testing.T) {
	api := &fakeAPI{
		bodies: map[string]string{"a": statsJSON(1), "b": statsJSON(2), "d": statsJSON(4), "e": "{broken"},
		errs:   map[string]error{"c": errors.New("gone")},
	}
	got := NewService(api).Once(context.Background(), []string{"a", "b", "c", "d", "e"})
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "b" || got[2].ID != "d" {
		t.Fatalf("samples = %+v, want a, b, d", got)
	}
	if m := memUsages(got); m[0] != 1 || m[1] != 2 || m[2] != 4 {
		t.Fatalf("mem usages = %v", m)
	}
	if n := api.closed.Load(); n != 4 {
		t.Fatalf("closed %d bodies, want 4", n)
	}
	for _, o := range api.opts {
		if o.Stream || !o.IncludePreviousSample {
			t.Fatalf("options = %+v, want stream=false with a previous sample", o)
		}
	}
}

func TestOnceGivesUpOnAHungRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		api := &fakeAPI{
			bodies: map[string]string{"a": statsJSON(1), "c": statsJSON(3)},
			hang:   map[string]bool{"b": true},
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		started := time.Now()
		got := NewService(api).Once(ctx, []string{"a", "b", "c"})
		if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
			t.Errorf("samples = %+v, want a and c", got)
		}
		if took := time.Since(started); took != sampleTimeout {
			t.Errorf("the round took %v, want %v", took, sampleTimeout)
		}
	})
}

func TestOnceCapsRequestsInFlight(t *testing.T) {
	api := &fakeAPI{
		bodies:  map[string]string{},
		gate:    make(chan struct{}),
		started: make(chan string, 16),
	}
	ids := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}
	for _, id := range ids {
		api.bodies[id] = statsJSON(1)
	}

	done := make(chan []Sample)
	go func() { done <- NewService(api).Once(context.Background(), ids) }()

	for range maxInFlight {
		select {
		case <-api.started:
		case <-time.After(waitTimeout):
			t.Fatal("fewer requests started than the cap")
		}
	}
	select {
	case id := <-api.started:
		t.Fatalf("request %s started beyond the cap", id)
	case <-time.After(50 * time.Millisecond):
	}
	close(api.gate)

	select {
	case got := <-done:
		if len(got) != len(ids) {
			t.Fatalf("got %d samples, want %d", len(got), len(ids))
		}
		for i, s := range got {
			if s.ID != ids[i] {
				t.Fatalf("sample %d is %s, want %s", i, s.ID, ids[i])
			}
		}
	case <-time.After(waitTimeout):
		t.Fatal("Once did not return")
	}
	if api.maxIn != maxInFlight {
		t.Fatalf("max in flight = %d, want %d", api.maxIn, maxInFlight)
	}
}

func TestPollEmitsRoundsAndStopsOnCancel(t *testing.T) {
	api := &fakeAPI{bodies: map[string]string{"a": statsJSON(1)}}
	ctx, cancel := context.WithCancel(context.Background())
	emits := make(chan []Sample, 16)
	done := make(chan struct{})
	go func() {
		NewService(api).Poll(ctx, time.Millisecond, func() []string { return []string{"a", "missing"} }, func(s []Sample) { emits <- s })
		close(done)
	}()

	for range 3 {
		select {
		case s := <-emits:
			if len(s) != 1 || s[0].ID != "a" {
				t.Fatalf("emitted %+v", s)
			}
		case <-time.After(waitTimeout):
			t.Fatal("no round emitted")
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(waitTimeout):
		t.Fatal("Poll did not return after cancel")
	}
}

func TestPollEmitsEmptyRounds(t *testing.T) {
	for name, ids := range map[string][]string{
		"nothing runs":   nil,
		"container gone": {"gone"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			emits := make(chan []Sample, 16)
			go NewService(&fakeAPI{}).Poll(ctx, time.Millisecond,
				func() []string { return ids },
				func(s []Sample) {
					select {
					case emits <- s:
					case <-ctx.Done():
					}
				})

			for range 3 {
				select {
				case s := <-emits:
					// The frontend gets the round as JSON: a list, not null.
					if b, err := json.Marshal(s); err != nil || string(b) != "[]" {
						t.Fatalf("round = %s, %v, want []", b, err)
					}
				case <-time.After(waitTimeout):
					t.Fatal("no round emitted")
				}
			}
		})
	}
}

func TestPollRoundsDoNotOverlap(t *testing.T) {
	api := &fakeAPI{
		bodies:  map[string]string{"a": statsJSON(1)},
		gate:    make(chan struct{}),
		started: make(chan string, 16),
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var rounds atomic.Int32
	emits := make(chan []Sample, 16)
	go NewService(api).Poll(ctx, time.Millisecond,
		func() []string { rounds.Add(1); return []string{"a"} },
		func(s []Sample) { emits <- s })

	<-api.started
	time.Sleep(30 * time.Millisecond) // many intervals while the first round hangs
	if n := rounds.Load(); n != 1 {
		t.Fatalf("%d rounds started while the first one ran", n)
	}
	close(api.gate)
	select {
	case <-emits:
	case <-time.After(waitTimeout):
		t.Fatal("first round did not emit")
	}
	select {
	case <-api.started:
	case <-time.After(waitTimeout):
		t.Fatal("second round did not start")
	}
}

// streamAPI serves a stats stream through a pipe that, like the real
// client, is closed when ctx is cancelled.
type streamAPI struct {
	body string
	keep bool // keep the stream open after body
	err  error
	opts client.ContainerStatsOptions

	host         atomic.Pointer[container.HostConfig]
	inspectFails atomic.Bool
	inspects     atomic.Int32
}

func (f *streamAPI) ContainerInspect(context.Context, string, client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.inspects.Add(1)
	if f.inspectFails.Load() {
		return client.ContainerInspectResult{}, errors.New("busy")
	}
	return client.ContainerInspectResult{Container: container.InspectResponse{HostConfig: f.host.Load()}}, nil
}

func (f *streamAPI) ContainerStats(ctx context.Context, _ string, opts client.ContainerStatsOptions) (client.ContainerStatsResult, error) {
	f.opts = opts
	if f.err != nil {
		return client.ContainerStatsResult{}, f.err
	}
	r, w := io.Pipe()
	go func() {
		_, _ = io.WriteString(w, f.body)
		if !f.keep {
			_ = w.Close()
			return
		}
		<-ctx.Done()
		_ = w.CloseWithError(ctx.Err())
	}()
	return client.ContainerStatsResult{Body: r}, nil
}

func TestStream(t *testing.T) {
	tests := []struct {
		name    string
		api     *streamAPI
		cancel  bool
		want    []uint64
		wantErr bool
	}{
		{name: "ends with the stream", api: &streamAPI{body: statsJSON(1) + "\n" + statsJSON(2) + "\n" + statsJSON(3) + "\n"}, want: []uint64{1, 2, 3}},
		{name: "cancel", api: &streamAPI{body: statsJSON(1) + "\n", keep: true}, cancel: true, want: []uint64{1}},
		{name: "broken json", api: &streamAPI{body: statsJSON(1) + "\n{bro"}, want: []uint64{1}, wantErr: true},
		{name: "request fails", api: &streamAPI{err: errors.New("no such container")}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var got []uint64
			err := NewService(tt.api).Stream(ctx, "c1", func(s Sample) {
				got = append(got, s.MemUsage)
				if tt.cancel && len(got) == len(tt.want) {
					cancel()
				}
			})
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("samples = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("samples = %v, want %v", got, tt.want)
				}
			}
			if tt.api.err == nil && !tt.api.opts.Stream {
				t.Fatal("Stream did not ask for a stream")
			}
		})
	}
}
