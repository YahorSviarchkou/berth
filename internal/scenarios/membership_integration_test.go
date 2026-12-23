//go:build integration

package scenarios

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/YahorSviarchkou/berth/internal/compose"
	"github.com/YahorSviarchkou/berth/internal/docker"
)

// TestProjectMembershipIntegration runs a compose project of its own,
// berth-dev-member-it, beside a container started with docker run from its
// image and mounting its volume: the container must stay out of the project
// and survive its removal. It also checks the sources of three images: one
// compose built, one built with docker build that a service with a build
// section uses (as unlabelled as the ones some compose versions build), and
// one a service only names.
func TestProjectMembershipIntegration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	t.Cleanup(cancel)

	api, err := docker.Connect()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { api.Close() })
	engine := docker.NewService(api)
	cli := compose.NewCLI(api.DaemonHost())
	if err := cli.Check(ctx); err != nil {
		t.Skipf("no compose CLI: %v", err)
	}

	const (
		name     = "berth-dev-member-it"
		made     = name + "-made"
		prebuilt = name + "-prebuilt"
		plain    = name + "-plain"
		volume   = name + "_data"
		oneoff   = name + "-oneoff"
		byHand   = name + "-by-hand"
	)
	dir := t.TempDir()
	write := func(file, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// ENV makes the images differ, so each has an ID of its own.
	for _, who := range []string{"made", "prebuilt", "plain"} {
		write(who+".Dockerfile", "FROM alpine:3.20\nLABEL berth.test=true\nENV WHO="+who+"\nCMD [\"sleep\", \"infinity\"]\n")
	}
	write("compose.yaml", `name: `+name+`
services:
  made:
    build: {context: ., dockerfile: made.Dockerfile}
    init: true
    volumes: ["data:/data"]
    labels: {berth.test: "true"}
  prebuilt:
    build: {context: ., dockerfile: prebuilt.Dockerfile}
    init: true
    labels: {berth.test: "true"}
  plain:
    image: `+plain+`
    init: true
    labels: {berth.test: "true"}
volumes:
  data:
    labels: {berth.test: "true"}
`)
	p := compose.Project{Name: name, WorkingDir: dir, ConfigFiles: []string{filepath.Join(dir, "compose.yaml")}}

	command := func(args ...string) ([]byte, error) {
		cmd := exec.Command("docker", args...)
		cmd.Env = append(cmd.Environ(), "DOCKER_HOST="+api.DaemonHost())
		return cmd.CombinedOutput()
	}
	run := func(args ...string) {
		t.Helper()
		if out, err := command(args...); err != nil {
			t.Fatalf("docker %v: %v\n%s", args, err, out)
		}
	}
	inProject := []string{"compose", "--project-name=" + name, "--project-directory=" + dir, "--file=" + p.ConfigFiles[0]}
	t.Cleanup(func() {
		// Only what the test makes, by name; a failure can leave less.
		for _, args := range [][]string{
			{"rm", "--force", byHand},
			append(slices.Clone(inProject), "down", "--volumes", "--timeout=1"),
			{"rm", "--force", oneoff},
			{"image", "rm", made},
			{"image", "rm", prebuilt},
			{"image", "rm", plain},
		} {
			if out, err := command(args...); err != nil && !strings.Contains(strings.ToLower(string(out)), "no such") {
				t.Errorf("clean up: docker %v: %v\n%s", args, err, out)
			}
		}
	})

	for _, img := range []string{prebuilt, plain} {
		who := strings.TrimPrefix(img, name+"-")
		run("build", "--tag="+img, "--file="+filepath.Join(dir, who+".Dockerfile"), dir)
	}
	var lines []string
	if err := cli.UpAll(ctx, p, func(l string) { lines = append(lines, l) }); err != nil {
		t.Fatalf("up: %v\n%q", err, lines)
	}
	run(append(slices.Clone(inProject), "run", "--detach", "--no-deps", "--name="+oneoff, "made")...)
	// The labels are the ones the container inherits when compose labels
	// its images; given here for the versions that do not.
	run("run", "--detach", "--init", "--name="+byHand, "--label=berth.test=true",
		"--label="+docker.ProjectLabel+"="+name, "--label=com.docker.compose.service=made",
		"--volume="+volume+":/data", made)

	imgs, cs, err := engine.Images(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var grouped []string
	standalone := false
	for _, g := range compose.GroupContainers(cs) {
		for _, c := range g.Containers {
			if g.Project.Name == name {
				grouped = append(grouped, c.Name)
			}
			standalone = standalone || g.Standalone && c.Name == byHand
		}
	}
	slices.Sort(grouped)
	want := []string{name + "-made-1", oneoff, name + "-plain-1", name + "-prebuilt-1"}
	if !slices.Equal(grouped, want) || !standalone {
		t.Errorf("group = %q, %s standalone: %v; want %q and standalone", grouped, byHand, standalone, want)
	}

	sources := map[string]compose.Source{}
	for i, src := range compose.ImageSources(imgs, cs) {
		for _, tag := range imgs[i].RepoTags {
			sources[strings.TrimSuffix(tag, ":latest")] = src
		}
	}
	for img, want := range map[string]compose.Source{
		made:     {Kind: "compose", Path: filepath.Join(dir, "made.Dockerfile")},
		prebuilt: {Kind: "compose", Path: filepath.Join(dir, "prebuilt.Dockerfile")},
		plain:    {Kind: "local"},
	} {
		if sources[img] != want {
			t.Errorf("source of %s = %+v, want %+v", img, sources[img], want)
		}
	}

	res, err := engine.ProjectResources(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	var ids, listed, networks []string
	for _, c := range res.Containers {
		ids, listed = append(ids, c.ID), append(listed, c.Name)
	}
	for _, n := range res.Networks {
		networks = append(networks, n.ID)
	}
	if !slices.Equal(listed, want) {
		t.Fatalf("containers to remove = %q, want %q", listed, want)
	}
	if len(res.Volumes) != 1 || res.Volumes[0].Name != volume || !slices.Equal(res.Volumes[0].UsedByOthers, []string{byHand}) {
		t.Errorf("volumes = %+v, want %s used by %s", res.Volumes, volume, byHand)
	}

	// The volume is asked for too, as a caller that ignores UsedByOthers
	// would: the Engine keeps it while the other container is there.
	err = engine.RemoveProject(ctx, ids, networks, []string{volume})
	if err == nil || !strings.Contains(err.Error(), "could not remove volume "+volume) {
		t.Errorf("removing the project with a volume in use: err = %v", err)
	}
	if cs, err = engine.Containers(ctx); err != nil {
		t.Fatal(err)
	}
	left := []string{}
	for _, c := range cs {
		if strings.HasPrefix(c.Name, name) {
			left = append(left, c.Name+" "+c.State)
		}
	}
	if !slices.Equal(left, []string{byHand + " running"}) {
		t.Errorf("after Remove project: %q, want only %s, running", left, byHand)
	}
}
