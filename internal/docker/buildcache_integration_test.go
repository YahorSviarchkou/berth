//go:build integration

package docker

import (
	"context"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/moby/moby/client"
)

// pruneHostEnv names the Engine whose build cache the test may delete.
const pruneHostEnv = "BERTH_TEST_PRUNE_HOST"

// throwawayEngine returns a client of the Engine pruneHostEnv names, and
// skips the test without one. It never falls back to the machine's own
// Engine, and refuses any that is not on a loopback port and started with
// the label berth.test=true:
//
//	docker run -d --privileged --name berth-dev-dind-cache --label berth.test=true \
//	  -e DOCKER_TLS_CERTDIR= -p 127.0.0.1:23799:2375 docker:dind \
//	  --host=tcp://0.0.0.0:2375 --tls=false --label=berth.test=true
//	BERTH_TEST_PRUNE_HOST=tcp://127.0.0.1:23799 go test -tags integration -run BuildCache ./internal/docker
//	docker rm --force --volumes berth-dev-dind-cache
func throwawayEngine(ctx context.Context, t *testing.T) (*client.Client, string) {
	t.Helper()
	host := os.Getenv(pruneHostEnv)
	if host == "" {
		t.Skipf("it deletes the build cache: set %s to an Engine made for it", pruneHostEnv)
	}
	u, err := url.Parse(host)
	if err != nil {
		t.Fatal(err)
	}
	if ip, err := netip.ParseAddr(u.Hostname()); u.Scheme != "tcp" || err != nil || !ip.IsLoopback() {
		t.Fatalf("%s = %q, want tcp://127.0.0.1:<port>", pruneHostEnv, host)
	}
	cli, err := client.New(client.WithHost(host))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	res, err := cli.Info(ctx, client.InfoOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if cli.DaemonHost() != host || !slices.Contains(res.Info.Labels, "berth.test=true") {
		t.Fatalf("the Engine at %s has no label berth.test=true: not one to delete from", cli.DaemonHost())
	}
	return cli, host
}

func TestBuildCacheIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cli, host := throwawayEngine(ctx, t)
	s := NewService(cli)

	dir := t.TempDir()
	const dockerfile = `FROM alpine:3.20 AS app
RUN head -c 3000000 /dev/urandom > /kept
FROM alpine:3.20 AS extra
RUN head -c 5000000 /dev/urandom > /unused
`
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(dockerfile), 0o600); err != nil {
		t.Fatal(err)
	}
	// The first build leaves an image, the second only cache.
	for _, args := range [][]string{
		{"--target", "app", "--tag", "berth-dev-cache"},
		{"--target", "extra", "--output", "type=cacheonly"},
	} {
		args = append([]string{"--host", host, "build", "--no-cache"}, args...)
		if out, err := exec.CommandContext(ctx, "docker", append(args, dir)...).CombinedOutput(); err != nil {
			t.Fatalf("docker %v: %v\n%s", args, err, out)
		}
	}

	before, err := s.BuildCache(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if before.Unused < 5_000_000 || before.Unused > before.Size || before.Shared < 3_000_000 {
		t.Errorf("before: %+v, want the unused step in Unused and the image's in Shared", before)
	}
	freed, err := s.CleanBuildCache(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if freed < 5_000_000 || freed > before.Unused {
		t.Errorf("freed %d of up to %d", freed, before.Unused)
	}
	after, err := s.BuildCache(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if after.Unused != 0 {
		t.Errorf("after: %+v, want nothing unused", after)
	}
	if _, err := cli.ImageInspect(ctx, "berth-dev-cache"); err != nil {
		t.Errorf("the image is gone: %v", err)
	}
}
