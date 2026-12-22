package stats

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
)

func TestNearLimit(t *testing.T) {
	tests := []struct {
		used, limit float64
		want        bool
	}{
		{179.9, 200, false},
		{180, 200, true},
		{203, 200, true},
		{1439.9, 1600, false},
		{1440, 1600, true},
		{44.9, 50, false},
		{45, 50, true},
		{0, 0, false},
		{100, 0, false},
		{0, 200, false},
	}
	for _, tt := range tests {
		if got := nearLimit(tt.used, tt.limit); got != tt.want {
			t.Errorf("nearLimit(%v, %v) = %v, want %v", tt.used, tt.limit, got, tt.want)
		}
	}
}

func hostConfig(nano, quota, period int64, cpuset string) *container.HostConfig {
	return &container.HostConfig{Resources: container.Resources{
		NanoCPUs: nano, CPUQuota: quota, CPUPeriod: period, CpusetCpus: cpuset,
	}}
}

func TestCPULimit(t *testing.T) {
	tests := []struct {
		name string
		hc   *container.HostConfig
		want float64
	}{
		{"no host config", nil, 0},
		{"no limit", hostConfig(0, 0, 0, ""), 0},
		{"cpus", hostConfig(2e9, 0, 0, ""), 2},
		{"half a cpu", hostConfig(5e8, 0, 0, ""), 0.5},
		{"quota and period", hostConfig(0, 75_000, 50_000, ""), 1.5},
		{"quota with the default period", hostConfig(0, 150_000, 0, ""), 1.5},
		{"unlimited quota", hostConfig(0, -1, 100_000, ""), 0},
		{"period alone", hostConfig(0, 0, 50_000, ""), 0},
		{"cpuset", hostConfig(0, 0, 0, "0-2,5"), 4},
		{"smallest is the cpuset", hostConfig(4e9, 0, 0, "0,1"), 2},
		{"smallest is the quota", hostConfig(0, 50_000, 100_000, "0-3"), 0.5},
		{"smallest is cpus", hostConfig(1e9, 300_000, 100_000, "0-3"), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := cpuLimit(tt.hc); got != tt.want {
				t.Fatalf("cpuLimit = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCpusetSize(t *testing.T) {
	tests := map[string]int{
		"": 0, " ": 0, "0": 1, "3": 1, "0-3": 4, "0-2,5": 4, "0,1,1": 2, "0-3,2-5": 6,
		" 0 - 1 , 4\n": 3, "a": 0, "0-": 0, "3-1": 0, "-1": 0, "0,,1": 0, "0-99999999": 0,
	}
	for list, want := range tests {
		if got := cpusetSize(list); got != want {
			t.Errorf("cpusetSize(%q) = %d, want %d", list, got, want)
		}
	}
}

func TestWithCPULimit(t *testing.T) {
	tests := []struct {
		name     string
		percent  float64
		online   int
		limit    float64
		wantMax  float64
		wantNear bool
	}{
		{"no limit uses the online cores", 106, 16, 0, 1600, false},
		{"own limit", 190, 16, 2, 200, true},
		{"own limit, below", 179, 16, 2, 200, false},
		{"limit above the machine", 390, 4, 8, 400, true},
		{"online cores unknown", 10, 0, 2, 200, false},
		{"nothing known", 0, 0, 0, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Sample{CPUPercent: tt.percent, OnlineCPUs: tt.online}.withCPULimit(tt.limit)
			if got.CPUMax != tt.wantMax || got.CPUNear != tt.wantNear {
				t.Fatalf("max %v near %v, want %v %v", got.CPUMax, got.CPUNear, tt.wantMax, tt.wantNear)
			}
		})
	}
}

func TestMemNear(t *testing.T) {
	for usage, want := range map[uint64]bool{899: false, 900: true, 1000: true} {
		r := container.StatsResponse{MemoryStats: container.MemoryStats{Usage: usage, Limit: 1000}}
		if got := fromResponse("a", r).MemNear; got != want {
			t.Errorf("%d of 1000: near = %v, want %v", usage, got, want)
		}
	}
}

// cpuJSON is a sample of 190 % of a core on 16 cores.
func cpuJSON() string {
	b, _ := json.Marshal(container.StatsResponse{
		CPUStats:    container.CPUStats{CPUUsage: container.CPUUsage{TotalUsage: 190}, SystemUsage: 1700, OnlineCPUs: 16},
		PreCPUStats: container.CPUStats{SystemUsage: 100},
	})
	return string(b)
}

func onlyMax(t *testing.T, samples []Sample) float64 {
	t.Helper()
	if len(samples) != 1 {
		t.Fatalf("got %d samples, want 1", len(samples))
	}
	return samples[0].CPUMax
}

func TestOnceInspectsEachContainerOnce(t *testing.T) {
	api := &fakeAPI{
		bodies: map[string]string{"a": cpuJSON(), "b": cpuJSON()},
		hosts:  map[string]*container.HostConfig{"a": hostConfig(2e9, 0, 0, "")},
	}
	s := NewService(api)
	for range 3 {
		got := s.Once(context.Background(), []string{"a", "b"})
		if len(got) != 2 || got[0].CPUMax != 200 || !got[0].CPUNear || got[1].CPUMax != 1600 || got[1].CPUNear {
			t.Fatalf("samples = %+v, want a near 200 and b at 1600", got)
		}
	}
	if n := api.inspects["a"] + api.inspects["b"]; n != 2 {
		t.Fatalf("%d inspects, want one per container", n)
	}
}

func TestOnceFallsBackToCoresAndRetries(t *testing.T) {
	api := &fakeAPI{
		bodies:      map[string]string{"a": cpuJSON()},
		hosts:       map[string]*container.HostConfig{"a": hostConfig(2e9, 0, 0, "")},
		inspectErrs: map[string]error{"a": errors.New("busy")},
	}
	s := NewService(api)
	if got := onlyMax(t, s.Once(context.Background(), []string{"a"})); got != 1600 {
		t.Fatalf("max after a failed inspect = %v, want 1600", got)
	}
	api.inspectErrs = nil
	if got := onlyMax(t, s.Once(context.Background(), []string{"a"})); got != 200 {
		t.Fatalf("max on the next refresh = %v, want 200", got)
	}
}

func TestForgetLimits(t *testing.T) {
	const full, other = "aaaaaaaaaaaaffff", "bbbbbbbbbbbbffff"
	for _, tt := range []struct {
		name, forget string
		want         float64
	}{
		{"the updated container", full, 400},
		{"another container", other, 200},
		{"all after a reconnect", "", 400},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Asked for by its short ID; events carry the full one.
			id := full[:12]
			api := &fakeAPI{
				bodies: map[string]string{id: cpuJSON()},
				hosts:  map[string]*container.HostConfig{id: hostConfig(2e9, 0, 0, "")},
			}
			s := NewService(api)
			s.Once(context.Background(), []string{id})
			api.hosts[id] = hostConfig(4e9, 0, 0, "")
			s.ForgetLimits(tt.forget)
			if got := onlyMax(t, s.Once(context.Background(), []string{id})); got != tt.want {
				t.Fatalf("max = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestInspectUnderWayDuringForgetIsNotCached(t *testing.T) {
	api := &fakeAPI{
		bodies: map[string]string{"a": cpuJSON()},
		hosts:  map[string]*container.HostConfig{"a": hostConfig(2e9, 0, 0, "")},
	}
	s := NewService(api)
	api.onInspect = func() { s.ForgetLimits("a") }
	s.Once(context.Background(), []string{"a"})
	api.onInspect = nil
	api.hosts["a"] = hostConfig(4e9, 0, 0, "")
	if got := onlyMax(t, s.Once(context.Background(), []string{"a"})); got != 400 {
		t.Fatalf("max = %v, want the limit read after the update, 400", got)
	}
}

func TestStreamReadsTheLimitAgain(t *testing.T) {
	line := cpuJSON() + "\n"
	tests := []struct {
		name  string
		lines int
		// before runs ahead of the nth sample (from 0).
		before       func(n int, s *Service, api *streamAPI)
		fail         bool
		want         []float64
		wantInspects int32
	}{
		{
			name: "after an update", lines: 3,
			before: func(n int, s *Service, api *streamAPI) {
				if n == 1 {
					api.host.Store(hostConfig(4e9, 0, 0, ""))
					s.ForgetLimits("c1")
				}
			},
			want: []float64{200, 400, 400}, wantInspects: 2,
		},
		{
			name: "after a failure, not on every sample", lines: 8, fail: true,
			before: func(n int, s *Service, api *streamAPI) {
				if n == 1 {
					api.inspectFails.Store(false)
				}
			},
			want: []float64{1600, 1600, 1600, 1600, 1600, 1600, 200, 200}, wantInspects: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			api := &streamAPI{body: strings.Repeat(line, tt.lines)}
			api.host.Store(hostConfig(2e9, 0, 0, ""))
			api.inspectFails.Store(tt.fail)
			s := NewService(api)
			var got []float64
			err := s.Stream(context.Background(), "c1", func(sample Sample) {
				got = append(got, sample.CPUMax)
				tt.before(len(got), s, api)
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("maximums = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("maximums = %v, want %v", got, tt.want)
				}
			}
			if n := api.inspects.Load(); n != tt.wantInspects {
				t.Fatalf("%d inspects, want %d", n, tt.wantInspects)
			}
		})
	}
}

func TestOnceCapsInspectsInFlight(t *testing.T) {
	var in, most atomic.Int32
	ids := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}
	api := &fakeAPI{bodies: map[string]string{}}
	for _, id := range ids {
		api.bodies[id] = cpuJSON()
	}
	api.onInspect = func() {
		n := in.Add(1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		in.Add(-1)
	}
	if got := NewService(api).Once(context.Background(), ids); len(got) != len(ids) {
		t.Fatalf("got %d samples, want %d", len(got), len(ids))
	}
	if n := most.Load(); n > maxInFlight {
		t.Fatalf("%d inspects in flight, want at most %d", n, maxInFlight)
	}
}
