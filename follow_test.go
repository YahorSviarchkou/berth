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
