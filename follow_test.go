package main

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/logs"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// logsAPI serves a log that ends after body, or with block set one that
// stays open until the stream is stopped.
type logsAPI struct {
	body  string
	block bool
}

func (f *logsAPI) ContainerInspect(context.Context, string, client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	return client.ContainerInspectResult{Container: container.InspectResponse{Config: &container.Config{Tty: true}}}, nil
}

func (f *logsAPI) ContainerLogs(ctx context.Context, _ string, _ client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	if !f.block {
		return io.NopCloser(strings.NewReader(f.body)), nil
	}
	r, w := io.Pipe()
	go func() {
		<-ctx.Done()
		w.Close()
	}()
	return r, nil
}

func followApp(api logs.API) (*App, *recorder) {
	a := NewApp(nil, errors.New("no docker"), nil, scenarios.NewStore(""), "")
	a.docker = docker.NewService(nil) // only ready() looks at it
	a.logs = logs.NewService(api)
	rec := &recorder{}
	a.attach(rec.emit, func(string) {})
	return a, rec
}

func TestFollowLogsReportsTheEndOfTheLog(t *testing.T) {
	a, rec := followApp(&logsAPI{body: "2026-12-16T10:00:00Z last words\n"})
	gen, err := a.FollowLogs("c1", 100)
	if err != nil || gen == 0 {
		t.Fatalf("FollowLogs = %d, %v", gen, err)
	}
	a.streams.wait()

	got := rec.take()
	if len(got) != 2 || got[0].name != eventLogsLines {
		t.Fatalf("emitted %v, want the lines and then the end", got)
	}
	if want := (emitted{eventStreamEnded, StreamEnded{Kind: "logs", ContainerID: "c1", Gen: gen}}); !reflect.DeepEqual(got[1], want) {
		t.Fatalf("emitted %v, want %v", got[1], want)
	}
}

func TestFollowLogsStoppedSendsNoEnd(t *testing.T) {
	a, rec := followApp(&logsAPI{block: true})
	gen, err := a.FollowLogs("c1", 100)
	if err != nil {
		t.Fatal(err)
	}
	a.StopLogs(gen)
	a.streams.wait()
	if got := rec.take(); len(got) != 0 {
		t.Fatalf("a stopped stream emitted %v", got)
	}
}

type listAPI struct {
	docker.API
	items []container.Summary
	err   error
}

func (f *listAPI) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	return client.ContainerListResult{Items: f.items}, f.err
}

func TestFollowProjectLogs(t *testing.T) {
	a, rec := followApp(&logsAPI{body: "2026-12-16T10:00:00Z last words\n"})
	list := &listAPI{items: []container.Summary{{
		ID: "c1", Names: []string{"/shop-api-1"}, State: "exited",
		Labels: map[string]string{docker.ProjectLabel: "shop", docker.OneoffLabel: "False"},
	}}}
	a.docker = docker.NewService(list)
	got := make(chan ProjectLogBatch, 8)
	a.attach(func(name string, data any) {
		rec.emit(name, data)
		if b, ok := data.(ProjectLogBatch); ok && len(b.Lines) > 0 {
			got <- b
		}
	}, func(string) {})

	gen, err := a.FollowProjectLogs("shop", 100)
	if err != nil || gen == 0 {
		t.Fatalf("FollowProjectLogs = %d, %v", gen, err)
	}
	b := <-got
	if b.Project != "shop" || b.Gen != gen || b.Lines[0].Text != "last words" {
		t.Fatalf("batch %+v", b)
	}
	// Hiding the window stops it, and says neither that it ended nor failed.
	a.streams.pause()
	a.streams.wait()
	for _, e := range rec.take() {
		if e.name != eventProjectLogs {
			t.Errorf("emitted %v", e)
		}
	}

	a.streams.resume()
	list.err = errors.New("down")
	gen, _ = a.FollowProjectLogs("shop", 100)
	a.streams.wait()
	events := rec.take()
	if len(events) != 1 || events[0].name != eventStreamError || events[0].data.(StreamError).Gen != gen {
		t.Errorf("a failed list emitted %v", events)
	}
}
