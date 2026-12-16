//go:build integration

package docker

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
)

// TestServiceIntegration runs the service against the real Engine on one
// container it starts itself (label berth.test=true); it touches nothing
// else.
func TestServiceIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	ctr, err := testcontainers.Run(ctx, "alpine:3.20",
		testcontainers.WithCmd("sleep", "300"),
		testcontainers.WithLabels(map[string]string{"berth.test": "true"}),
		testcontainers.WithEnv(map[string]string{"API_TOKEN": "x", "APP_MODE": "test"}),
		// sleep as PID 1 ignores SIGTERM; SIGKILL keeps Stop and Restart
		// from waiting out the stop timeout.
		testcontainers.WithConfigModifier(func(c *container.Config) { c.StopSignal = "SIGKILL" }),
	)
	if ctr != nil {
		t.Cleanup(func() {
			// The test removes the container itself; this only covers a
			// failure before that.
			if err := testcontainers.TerminateContainer(ctr); err != nil {
				t.Logf("terminate: %v", err)
			}
		})
	}
	if err != nil {
		t.Fatalf("start container: %v", err)
	}
	id := ctr.GetContainerID()

	cli, err := Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	s := NewService(cli)

	own := func() Container {
		t.Helper()
		cs, err := s.Containers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(cs, func(c Container) bool { return c.ID == id })
		if i < 0 {
			t.Fatalf("container %s missing from Containers", id)
		}
		return cs[i]
	}
	// The list can trail a stop or start that has already returned (seen on
	// Docker 28 on CI), so wait briefly for the state instead of reading once.
	waitState := func(want string) string {
		t.Helper()
		st := own().State
		for deadline := time.Now().Add(10 * time.Second); st != want && time.Now().Before(deadline); {
			time.Sleep(100 * time.Millisecond)
			st = own().State
		}
		return st
	}

	c := own()
	if c.State != "running" || c.Labels["berth.test"] != "true" || c.Image != "alpine:3.20" {
		t.Errorf("listed %+v", c)
	}

	d, err := s.Container(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != c.Name || d.Command != "sleep 300" {
		t.Errorf("detail %+v", d)
	}
	env := map[string]EnvVar{}
	for _, e := range d.Env {
		env[e.Name] = e
	}
	if e := env["API_TOKEN"]; e.Value != "x" || !e.Secret {
		t.Errorf("API_TOKEN = %+v, want value x marked secret", e)
	}
	if e := env["APP_MODE"]; e.Value != "test" || e.Secret {
		t.Errorf("APP_MODE = %+v, want value test not secret", e)
	}

	if err := s.Stop(ctx, id); err != nil {
		t.Fatal(err)
	}
	if st := waitState("exited"); st != "exited" {
		t.Errorf("after Stop state = %s, want exited", st)
	}
	if err := s.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if st := waitState("running"); st != "running" {
		t.Errorf("after Start state = %s, want running", st)
	}
	before, err := s.Container(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Restart(ctx, id); err != nil {
		t.Fatal(err)
	}
	after, err := s.Container(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.State != "running" || after.StartedAt == before.StartedAt {
		t.Errorf("after Restart state = %s, started %s (was %s)", after.State, after.StartedAt, before.StartedAt)
	}

	imgs, _, err := s.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(imgs, func(img Image) bool { return img.ID == c.ImageID })
	if i < 0 {
		t.Fatalf("image %s missing from Images", c.ImageID)
	}
	if img := imgs[i]; !slices.Contains(img.RepoTags, "alpine:3.20") || !slices.Contains(img.UsedBy, c.Name) || img.Dangling {
		t.Errorf("image %+v, want alpine:3.20 used by %s", img, c.Name)
	}

	if err := s.Remove(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	cs, err := s.Containers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(cs, func(c Container) bool { return c.ID == id }) {
		t.Errorf("container %s still listed after Remove", id)
	}
}
