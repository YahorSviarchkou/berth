package notices

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/YahorSviarchkou/berth/internal/desktop"
	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// fakeDocker answers inspects; a container it does not know is an ordinary
// one. All fakes are used from one synctest bubble and read after Wait.
type fakeDocker struct {
	answers map[string]client.ContainerInspectResult
	errs    map[string]error
	asked   []string
	// policy is the restart policy of the containers without an answer.
	policy container.RestartPolicyMode
}

func (f *fakeDocker) ContainerInspect(_ context.Context, id string, _ client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.asked = append(f.asked, id)
	res, ok := f.answers[id]
	if !ok {
		res.Container.HostConfig = &container.HostConfig{RestartPolicy: container.RestartPolicy{Name: f.policy}}
	}
	return res, f.errs[id]
}

type fakeDesktop struct {
	unsupported bool
	sent        []desktop.Notification
}

func (f *fakeDesktop) CanNotify() bool { return !f.unsupported }

func (f *fakeDesktop) Notify(n desktop.Notification) error {
	f.sent = append(f.sent, n)
	return nil
}

type bench struct {
	*Service
	docker  *fakeDocker
	desktop *fakeDesktop
	focus   bool
	updates []Update
}

// run gives test a running Service on a fake clock. synctest fails the test
// when Run leaves a goroutine behind.
func run(t *testing.T, test func(t *testing.T, b *bench)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		b := &bench{docker: &fakeDocker{}, desktop: &fakeDesktop{}}
		b.Service = New(b.docker, b.desktop, "", func() bool { return b.focus },
			func(u Update) { b.updates = append(b.updates, u) })
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		go b.Run(ctx)
		test(t, b)
	})
}

// event sends a container event; attrs are key=value.
func (b *bench) event(id string, action events.Action, attrs ...string) {
	m := events.Message{Type: events.ContainerEventType, Action: action, Actor: events.Actor{
		ID: id, Attributes: map[string]string{"name": id},
	}}
	for _, kv := range attrs {
		k, v, _ := strings.Cut(kv, "=")
		m.Actor.Attributes[k] = v
	}
	b.Handle(m)
}

func (b *bench) die(id string, code int, attrs ...string) {
	b.event(id, events.ActionDie, append(attrs, "exitCode="+strconv.Itoa(code), "execDuration=1")...)
}

// settle lets the open batches come due.
func settle() {
	time.Sleep(batchWindow + time.Millisecond)
	synctest.Wait()
}

func (b *bench) texts() []string {
	out := []string{}
	for _, n := range b.State().Items {
		out = append(out, n.Text)
	}
	return out
}

func (b *bench) want(t *testing.T, texts ...string) {
	t.Helper()
	if got := b.texts(); !reflect.DeepEqual(got, append([]string{}, texts...)) {
		t.Errorf("entries %q, want %q", got, texts)
	}
}

// added counts the updates that brought news.
func (b *bench) added() int {
	n := 0
	for _, u := range b.updates {
		if u.Added != "" {
			n++
		}
	}
	return n
}

func inProject(name string) []string {
	return []string{docker.ProjectLabel + "=" + name, docker.OneoffLabel + "=False"}
}

// The sequences are those Docker 29 sends, and the order of older Engines
// where it differs.
func TestExits(t *testing.T) {
	kill := func(b *bench, signal string) { b.event("c", events.ActionKill, "signal="+signal) }
	tests := []struct {
		name string
		do   func(b *bench)
		want []string
	}{
		{"exit 0", func(b *bench) { b.die("c", 0) }, nil},
		{"exit 1", func(b *bench) { b.die("c", 1) }, []string{"c failed (exit code 1)"}},
		{"command not found", func(b *bench) { b.die("c", 127) }, []string{"c failed (exit code 127)"}},
		{"SIGINT, SIGKILL, SIGTERM", func(b *bench) { b.die("c", 130); b.die("c", 137); b.die("c", 143) }, nil},
		{"docker stop, exits 1", func(b *bench) { kill(b, "15"); b.event("c", events.ActionStop); b.die("c", 1) }, nil},
		{"docker stop, older Engine", func(b *bench) { kill(b, "15"); b.die("c", 1); b.event("c", events.ActionStop) }, nil},
		{"docker stop with a signal of the image", func(b *bench) { kill(b, "28"); b.die("c", 1); b.event("c", events.ActionStop) }, nil},
		{"docker kill", func(b *bench) { kill(b, "9"); b.die("c", 137) }, nil},
		{"docker restart, exits 1", func(b *bench) {
			kill(b, "15")
			b.event("c", events.ActionStop)
			b.die("c", 1)
			b.event("c", events.ActionStart)
			b.event("c", events.ActionRestart)
		}, nil},
		{"fails after a restart", func(b *bench) {
			kill(b, "15")
			b.event("c", events.ActionStop)
			b.event("c", events.ActionStart)
			b.die("c", 1)
		}, []string{"c failed (exit code 1)"}},
		{"reload signal, then exits 3", func(b *bench) { kill(b, "1"); b.die("c", 3) }, []string{"c failed (exit code 3)"}},
		{"ignored SIGTERM, fails later", func(b *bench) { kill(b, "15"); time.Sleep(time.Hour); b.die("c", 1) },
			[]string{"c failed (exit code 1)"}},
		{"out of memory", func(b *bench) { b.event("c", events.ActionOOM); b.die("c", 137) }, []string{"c ran out of memory"}},
		{"only a child ran out of memory", func(b *bench) { b.event("c", events.ActionOOM); b.die("c", 0) }, nil},
		{"out of memory, then killed", func(b *bench) { b.event("c", events.ActionOOM); kill(b, "9"); b.die("c", 137) }, nil},
		{"out of memory in the run before", func(b *bench) {
			b.event("c", events.ActionOOM)
			b.event("c", events.ActionStart)
			b.die("c", 137)
		}, nil},
		{"removed right after", func(b *bench) { b.die("c", 1); b.event("c", events.ActionDestroy) }, nil},
		{"docker compose run", func(b *bench) {
			b.die("c", 1, docker.ProjectLabel+"=shop", docker.OneoffLabel+"=True")
		}, nil},
		{"no exit code", func(b *bench) { b.event("c", events.ActionDie) }, nil},
		{"stop lost with the connection", func(b *bench) { kill(b, "15"); b.Missed(); b.die("c", 1) },
			[]string{"c failed (exit code 1)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run(t, func(t *testing.T, b *bench) {
				tt.do(b)
				settle()
				b.want(t, tt.want...)
				if got := b.added(); got != len(tt.want) {
					t.Errorf("%d updates with news, want %d", got, len(tt.want))
				}
			})
		})
	}
}

func TestInspectDecides(t *testing.T) {
	answer := func(autoRemove, tty, stdin bool) client.ContainerInspectResult {
		return client.ContainerInspectResult{Container: container.InspectResponse{
			HostConfig: &container.HostConfig{AutoRemove: autoRemove},
			Config:     &container.Config{Tty: tty, OpenStdin: stdin},
		}}
	}
	run(t, func(t *testing.T, b *bench) {
		b.docker.answers = map[string]client.ContainerInspectResult{
			"rm": answer(true, false, false), "it": answer(false, true, true),
			"tty": answer(false, true, false), "plain": answer(false, false, false),
		}
		b.docker.errs = map[string]error{
			"gone": errdefs.ErrNotFound.WithMessage("No such container"), "slow": errors.New("timeout"),
		}
		for _, id := range []string{"rm", "it", "tty", "plain", "gone", "slow"} {
			b.die(id, 1)
		}
		settle()
		b.want(t, "slow failed (exit code 1)", "plain failed (exit code 1)", "tty failed (exit code 1)")

		// The answer does not change, so nobody is asked twice.
		b.docker.asked = nil
		b.die("rm", 1)
		b.die("plain", 1)
		settle()
		if len(b.docker.asked) != 0 {
			t.Errorf("inspected %v again", b.docker.asked)
		}
	})
}

func TestProjectFailsTogether(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		b.docker.policy = container.RestartPolicyAlways
		b.die("broker-1", 1, inProject("brokers")...)
		time.Sleep(time.Second)
		b.die("broker-2", 1, inProject("brokers")...)
		b.die("other", 2)
		b.die("broker-3", 3, inProject("brokers")...)
		settle()
		b.want(t, "other failed (exit code 2)", "brokers: 3 containers failed")
		if n := b.State().Items[1]; n.Project != "brokers" || n.ContainerID != "" {
			t.Errorf("the group entry leads to %q, %q", n.Project, n.ContainerID)
		}
		want := desktop.Notification{ID: "failed-project-brokers", Title: "brokers: 3 containers failed", Body: "broker-1, broker-2, broker-3"}
		if len(b.desktop.sent) != 2 || b.desktop.sent[0] != want {
			t.Errorf("sent %+v, want first %+v", b.desktop.sent, want)
		}

		// One of them restarts and fails again, with one that had not.
		b.die("broker-2", 1, inProject("brokers")...)
		b.die("broker-4", 1, inProject("brokers")...)
		settle()
		b.want(t, "broker-4 failed (exit code 1)", "brokers: 3 containers failed, 4 times in all", "other failed (exit code 2)")
	})
}

func TestRestartLoop(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		b.docker.policy = container.RestartPolicyUnlessStopped
		attempt := func(ran string) {
			b.event("c", events.ActionStart)
			b.event("c", events.ActionDie, "exitCode=1", "execDuration="+ran)
			settle()
		}
		attempt("1")
		first := b.State().Items[0]
		b.die("other", 1)
		settle()
		b.Seen()
		for range 4 {
			time.Sleep(time.Minute)
			attempt("45")
		}
		b.want(t, "c failed 5 times (exit code 1)", "other failed (exit code 1)")
		st := b.State()
		if n := st.Items[0]; n.ID != first.ID || n.At <= first.At {
			t.Errorf("the entry went from %+v to %+v, want the same with a new age", first, n)
		}
		if b.added() != 2 || len(b.desktop.sent) != 2 || st.Unread != 0 {
			t.Errorf("%d news, %d notifications, %d unread; want 2, 2, 0", b.added(), len(b.desktop.sent), st.Unread)
		}

		// Cleared, it still shows that it fails, but is no news.
		b.Clear()
		attempt("1")
		b.want(t, "c failed 6 times (exit code 1)")
		if b.added() != 2 || b.State().Unread != 0 {
			t.Error("a loop became news again when the panel was cleared")
		}

		// It ran well for a while: the next failure is news, and replaces
		// the notification that may still be on screen.
		attempt("300")
		b.want(t, "c failed (exit code 1)", "c failed 6 times (exit code 1)")
		if len(b.desktop.sent) != 3 || b.desktop.sent[2].ID != b.desktop.sent[0].ID || b.State().Unread != 1 {
			t.Errorf("sent %+v with %d unread", b.desktop.sent, b.State().Unread)
		}
		if got := b.Subject(b.desktop.sent[0].ID); got != b.State().Items[0].ID {
			t.Errorf("a click leads to entry %q, want the newest", got)
		}
	})
}

// A failure after a start by hand is news at once: a new entry, counted on
// the badge and shown again.
func TestFailsAfterStartByHand(t *testing.T) {
	stop := func(b *bench) {
		b.event("c", events.ActionKill, "signal=15")
		b.event("c", events.ActionStop)
		b.die("c", 1)
	}
	fail := func(b *bench) { b.event("c", events.ActionStart); b.die("c", 1) }
	const once, twice = "c failed (exit code 1)", "c failed 2 times (exit code 1)"
	tests := []struct {
		name   string
		policy container.RestartPolicyMode
		do     func(b *bench)
		want   []string
		news   int
	}{
		{"docker start, no policy", "no", fail, []string{once, once}, 2},
		{"docker start, policy left empty", "", fail, []string{once, once}, 2},
		{"docker restart, no policy", "no", func(b *bench) { b.event("c", events.ActionStart); stop(b); fail(b) }, []string{once, once}, 2},
		{"docker restart, policy", "always", func(b *bench) { b.event("c", events.ActionStart); stop(b); fail(b) }, []string{once, once}, 2},
		{"the policy restarts it", "always", fail, []string{twice}, 1},
		{"on-failure used up, docker start", "on-failure", fail, []string{twice}, 1},
		{"loop stopped while it runs, docker start", "always",
			func(b *bench) {
				fail(b)
				settle()
				b.event("c", events.ActionStart)
				stop(b)
				time.Sleep(time.Hour)
				fail(b)
			},
			[]string{once, twice}, 2},
		{"loop stopped between attempts, docker start", "always",
			func(b *bench) { fail(b); settle(); b.event("c", events.ActionStop); fail(b) },
			[]string{once, twice}, 2},
		{"the loop goes on after the start by hand", "always",
			func(b *bench) { b.event("c", events.ActionStop); fail(b); settle(); fail(b) },
			[]string{twice, once}, 2},
		{"docker update takes the policy away", "always", func(b *bench) {
			b.docker.policy = "no"
			b.event("c", events.ActionUpdate)
			fail(b)
		}, []string{once, once}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run(t, func(t *testing.T, b *bench) {
				b.docker.policy = tt.policy
				b.die("c", 1)
				settle()
				tt.do(b)
				settle()
				b.want(t, tt.want...)
				if b.added() != tt.news || len(b.desktop.sent) != tt.news || b.State().Unread != tt.news {
					t.Errorf("%d news, %d notifications, %d unread; want %d of each",
						b.added(), len(b.desktop.sent), b.State().Unread, tt.news)
				}
				for _, n := range b.desktop.sent {
					if n.ID != b.desktop.sent[0].ID {
						t.Errorf("notification %q does not replace %q", n.ID, b.desktop.sent[0].ID)
					}
				}
			})
		})
	}
}

func TestUnhealthyOnceUntilHealthy(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		sick := func(id string, attrs ...string) { b.event(id, events.ActionHealthStatusUnhealthy, attrs...) }
		sick("api")
		settle()
		sick("api")
		b.event("api", events.ActionStart)
		sick("api")
		settle()
		b.want(t, "api is unhealthy")

		b.event("api", events.ActionHealthStatusHealthy)
		sick("api")
		settle()
		b.want(t, "api is unhealthy", "api is unhealthy")

		// A check that fails during docker stop says nothing.
		b.event("web", events.ActionKill, "signal=15")
		sick("web")
		sick("a", inProject("shop")...)
		sick("b", inProject("shop")...)
		settle()
		b.want(t, "shop: 2 containers are unhealthy", "api is unhealthy", "api is unhealthy")
		if len(b.docker.asked) != 0 {
			t.Errorf("inspected %v", b.docker.asked)
		}
	})
}

// A container may recover while the connection is down, unseen.
func TestUnhealthyAgainAfterLostEvents(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		b.event("api", events.ActionHealthStatusUnhealthy)
		settle()
		b.Missed()
		settle()
		b.want(t, "api is unhealthy")

		b.event("api", events.ActionHealthStatusUnhealthy)
		b.event("api", events.ActionHealthStatusUnhealthy)
		settle()
		b.want(t, "api is unhealthy", "api is unhealthy")
	})
}

func TestRuns(t *testing.T) {
	const secret = "exit status 1: TOKEN=hunter2"
	tests := []struct {
		run  scenarios.Run
		err  string
		want string
	}{
		{scenarios.Run{Name: "auth only", Project: "shop", Action: "up"}, "", "shop: auth only is up"},
		{scenarios.Run{Name: "auth only", Project: "shop", Action: "up"}, secret, "shop: auth only failed to come up"},
		{scenarios.Run{Name: "shop", Project: "shop", Action: "up-all"}, "", "shop: project is up"},
		{scenarios.Run{Name: "notes-app", Project: "notes-app", Action: scenarios.AppBuild}, "", "notes-app: image built"},
		{scenarios.Run{Name: "notes-app", Project: "notes-app", Action: scenarios.AppBuild}, secret, "notes-app: image build failed"},
		{scenarios.Run{Name: "notes-app", Project: "notes-app", Action: scenarios.AppUp}, secret, "notes-app: Build & Run failed"},
		{scenarios.Run{Name: "notes-app", Project: "notes-app", Action: scenarios.AppStart}, "", "notes-app: started"},
		{scenarios.Run{Name: "auth only", Project: "shop", Action: "stop"}, secret, "shop: auth only failed to stop"},
		{scenarios.Run{Name: "notes-app", Project: "notes-app", Action: scenarios.AppRemove}, secret, "notes-app: failed to remove"},
		{scenarios.Run{Name: strings.Repeat("é", 50), Project: "p", Action: "up"}, "", "p: " + strings.Repeat("é", 39) + "… is up"},
	}
	for _, tt := range tests {
		run(t, func(t *testing.T, b *bench) {
			tt.run.ID = "7"
			b.RunEnded(scenarios.Done{RunID: "7", Error: tt.err, Run: tt.run})
			synctest.Wait()
			b.want(t, tt.want)
			st := b.State()
			if n := st.Items[0]; n.RunID != "7" || n.Problem != (tt.err != "") {
				t.Errorf("entry %+v", n)
			}
			// Successes never raise the badge.
			if want := map[bool]int{true: 1}[tt.err != ""]; st.Unread != want {
				t.Errorf("%d unread, want %d", st.Unread, want)
			}
			if sent := fmt.Sprintf("%+v", b.desktop.sent); strings.Contains(sent, "hunter2") {
				t.Errorf("the run's error reached the desktop: %s", sent)
			}
		})
	}
	run(t, func(t *testing.T, b *bench) {
		b.RunEnded(scenarios.Done{RunID: "1", Error: scenarios.ErrCancelled.Error()})
		for _, action := range []string{"stop", scenarios.AppStop, scenarios.AppRemove} {
			b.RunEnded(scenarios.Done{RunID: "2", Run: scenarios.Run{ID: "2", Project: "shop", Action: action}})
		}
		synctest.Wait()
		if len(b.updates) != 0 || len(b.desktop.sent) != 0 || len(b.State().Items) != 0 {
			t.Errorf("a cancelled run, a stop or a removal gave a notice: %q", b.texts())
		}
	})
}

func TestWhereItShows(t *testing.T) {
	tests := []struct {
		name                          string
		focus, unsupported, switchOff bool
		toast, desktop                bool
	}{
		{name: "focused", focus: true, toast: true},
		{name: "not focused", desktop: true},
		{name: "not focused, switched off", switchOff: true},
		{name: "not focused, not Linux", unsupported: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run(t, func(t *testing.T, b *bench) {
				b.focus, b.desktop.unsupported = tt.focus, tt.unsupported
				if tt.switchOff {
					// There is no file to remember it in, and it holds anyway.
					if err := b.SetDesktop(false); err == nil {
						t.Error("no word that the switch is not remembered")
					}
				}
				b.die("c", 1)
				settle()
				if len(b.updates) != 1 || b.updates[0].Toast != tt.toast || b.updates[0].Added == "" {
					t.Fatalf("updates %+v, want one with toast %v", b.updates, tt.toast)
				}
				if got := len(b.desktop.sent) == 1; got != tt.desktop {
					t.Errorf("desktop notification: %v, want %v", got, tt.desktop)
				}
				if len(b.State().Items) != 1 {
					t.Error("no entry in the panel")
				}
			})
		})
	}
}

func TestKeepsTheLastEntries(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		for i := range maxItems + 3 {
			b.die("c"+strconv.Itoa(i), 1)
		}
		settle()
		st := b.State()
		if len(st.Items) != maxItems || st.Items[0].Text != "c52 failed (exit code 1)" || st.Unread != maxItems {
			t.Errorf("%d entries, %d unread, first %q", len(st.Items), st.Unread, st.Items[0].Text)
		}
		if st := b.Seen(); st.Unread != 0 || len(st.Items) != maxItems {
			t.Errorf("after opening: %d unread of %d", st.Unread, len(st.Items))
		}
		if st := b.Clear(); len(st.Items) != 0 || st.Items == nil {
			t.Errorf("after Clear all: %v", st.Items)
		}
	})
}

func TestSwitchIsRemembered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "berth", "notifications.json")
	open := func() *Service { return New(nil, &fakeDesktop{}, path, nil, nil) }

	if !open().State().Desktop {
		t.Error("off by default")
	}
	if err := open().SetDesktop(false); err != nil {
		t.Fatal(err)
	}
	if open().State().Desktop {
		t.Error("off was not remembered")
	}
	// Windows has no such modes.
	if runtime.GOOS != "windows" {
		for p, want := range map[string]os.FileMode{path: 0o600, filepath.Dir(path): 0o700} {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want {
				t.Errorf("mode of %s is %o, want %o", p, got, want)
			}
		}
	}
	if files, _ := os.ReadDir(filepath.Dir(path)); len(files) != 1 {
		t.Errorf("left behind %v", files)
	}

	for _, broken := range []string{"", "{broken", `{"desktop": "no"}`} {
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if !open().State().Desktop {
			t.Errorf("%q: not the default", broken)
		}
	}
	if err := open().SetDesktop(false); err != nil {
		t.Fatal(err)
	}
	if open().State().Desktop {
		t.Error("a broken file was not replaced")
	}
}

func TestExported(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		b.Exported("shop", "/home/me/Downloads/shop.log")
		synctest.Wait()
		st := b.State()
		if len(st.Items) != 1 || st.Unread != 0 || st.News {
			t.Fatalf("state = %+v, want one entry that is no news", st)
		}
		n := st.Items[0]
		if n.Kind != KindExport || n.Problem || n.Text != "shop: logs exported" || n.Path != "/home/me/Downloads/shop.log" {
			t.Errorf("entry = %+v", n)
		}
		if len(b.desktop.sent) != 0 {
			t.Errorf("sent %+v to the desktop, want nothing", b.desktop.sent)
		}
		// The open panel gets it, without a toast.
		if len(b.updates) != 1 || b.updates[0].Added != "" || b.updates[0].Toast || len(b.updates[0].State.Items) != 1 {
			t.Errorf("updates = %+v, want one plain update", b.updates)
		}
	})
}
