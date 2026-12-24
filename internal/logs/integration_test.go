//go:build integration

package logs

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
	"github.com/testcontainers/testcontainers-go"

	"github.com/YahorSviarchkou/berth/internal/docker"
)

// TestFollowProjectIntegration follows two containers of its own, labelled
// as the compose project berth-dev-logs-it: no line may be lost or sent
// twice where the history ends and following starts, nor over a restart.
func TestFollowProjectIntegration(t *testing.T) {
	const project = "berth-dev-logs-it"
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)

	cli, err := docker.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	engine := docker.NewService(cli)
	s := NewService(cli)

	ids := map[string]string{}
	for _, service := range []string{"api", "web"} {
		ctr, err := testcontainers.Run(ctx, "alpine:3.20",
			testcontainers.WithCmd("sh", "-c", "i=0; while :; do i=$((i+1)); echo $i; sleep 0.005; done"),
			testcontainers.WithLabels(map[string]string{
				"berth.test":        "true",
				docker.ProjectLabel: project,
				docker.OneoffLabel:  "False",
				serviceLabel:        service,
				replicaLabel:        "1",
			}),
			testcontainers.WithConfigModifier(func(c *container.Config) { c.StopSignal = "SIGKILL" }),
		)
		testcontainers.CleanupContainer(t, ctr)
		if err != nil {
			t.Fatalf("start %s: %v", service, err)
		}
		ids[service] = ctr.GetContainerID()
	}

	var mu sync.Mutex
	names := map[int]string{}
	lines := map[string][]string{}
	count := func(service string) int {
		mu.Lock()
		defer mu.Unlock()
		return len(lines[service])
	}
	waitMore := func(service string) {
		t.Helper()
		want := count(service) + 100
		for deadline := time.Now().Add(20 * time.Second); count(service) < want; {
			if time.Now().After(deadline) {
				t.Fatalf("no new lines of %s", service)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}

	followCtx, stop := context.WithCancel(ctx)
	defer stop()
	res := cli.Events(followCtx, client.EventsListOptions{Filters: make(client.Filters).Add("type", "container")})
	go func() {
		for {
			select {
			case m := <-res.Messages:
				s.Observe(m)
			case <-followCtx.Done():
				return
			}
		}
	}()
	done := make(chan error, 1)
	go func() {
		done <- s.FollowProject(followCtx, project, 5000, engine.Containers, func(b ProjectBatch) {
			mu.Lock()
			defer mu.Unlock()
			for _, src := range b.Sources {
				names[src.Index] = src.Service
				if src.Error != "" {
					t.Errorf("%s: %s", src.Service, src.Error)
				}
			}
			for _, l := range b.Lines {
				lines[names[l.Src]] = append(lines[names[l.Src]], l.Text)
			}
		})
	}()

	waitMore("api")
	waitMore("web")
	if err := engine.Restart(ctx, ids["api"]); err != nil {
		t.Fatal(err)
	}
	waitMore("api")
	waitMore("web")
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	// Each run counts from 1.
	runs := func(texts []string) (n int) {
		next := 1
		for i, text := range texts {
			if text == "1" {
				n, next = n+1, 1
			}
			if text != fmt.Sprint(next) {
				t.Fatalf("line %d is %q, want %d", i, text, next)
			}
			next++
		}
		return n
	}
	if n := runs(lines["api"]); n != 2 {
		t.Errorf("api: %d runs, want 2", n)
	}
	if n := runs(lines["web"]); n != 1 {
		t.Errorf("web: %d runs, want 1", n)
	}

	for _, id := range ids {
		if err := engine.Stop(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	cs, err := engine.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := ProjectSources(cs, project, []string{ids["api"], ids["web"]})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := s.ExportProject(ctx, sources, &out); err != nil {
		t.Fatal(err)
	}
	exported := map[string][]string{}
	var times []string
	for line := range strings.Lines(out.String()) {
		label, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " | ")
		at, text, _ := strings.Cut(rest, " ")
		times = append(times, at)
		exported[strings.TrimSpace(label)] = append(exported[strings.TrimSpace(label)], text)
	}
	if !slices.IsSorted(times) {
		t.Error("the export is not in the order of the timestamps")
	}
	if runs(exported["api-1"]) != 2 || runs(exported["web-1"]) != 1 {
		t.Errorf("exported %d and %d lines", len(exported["api-1"]), len(exported["web-1"]))
	}
	if len(exported["api-1"]) < len(lines["api"]) || len(exported["web-1"]) < len(lines["web"]) {
		t.Error("the export has fewer lines than the view")
	}
}
