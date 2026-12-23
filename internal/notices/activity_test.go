package notices

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"

	"github.com/YahorSviarchkou/berth/internal/docker"
	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// calm lets the activity of every project come due.
func calm() {
	time.Sleep(calmAfter + time.Millisecond)
	synctest.Wait()
}

// shop sends the events Docker 29 and compose 5 send for services of the
// project shop. The ID of a container is its service's name, with a mark
// for a recreated one.
type shop struct {
	*bench
	project string
}

func (s shop) send(id string, action events.Action, attrs ...string) {
	service := id
	if service[len(service)-1] == '+' {
		service = service[:len(service)-1]
	}
	s.event(id, action, append(append(inProject(s.project), serviceLabel+"="+service, numberLabel+"=1"), attrs...)...)
}

func (s shop) create(ids ...string) {
	for _, id := range ids {
		s.send(id, events.ActionCreate)
	}
}

func (s shop) start(ids ...string) {
	for _, id := range ids {
		s.send(id, events.ActionStart)
	}
}

func (s shop) exit(id, code string) {
	s.send(id, events.ActionDie, "exitCode="+code, "execDuration=1")
}

func (s shop) stop(ids ...string) {
	for _, id := range ids {
		s.send(id, events.ActionKill, "signal=15")
	}
	for _, id := range ids {
		s.send(id, events.ActionStop)
		s.exit(id, "143")
	}
}

func (s shop) destroy(ids ...string) {
	for _, id := range ids {
		s.send(id, events.ActionDestroy)
	}
}

func (s shop) restart(ids ...string) {
	s.stop(ids...)
	for _, id := range ids {
		s.send(id, events.ActionStart)
		s.send(id, events.ActionRestart)
	}
}

// job starts the one-shot service job, which ends well.
func (s shop) job() {
	s.start("job")
	s.exit("job", "0")
}

func TestActivity(t *testing.T) {
	tests := []struct {
		name   string
		policy container.RestartPolicyMode
		do     func(s shop)
		want   []string
	}{
		{"up", "", func(s shop) { s.create("api", "web", "job"); s.job(); s.start("api", "web") },
			[]string{"shop: 2 containers started"}},
		{"up, already running", "", func(s shop) { s.job() }, nil},
		{"up, one of them down", "", func(s shop) { s.start("api") }, []string{"shop: 1 container started"}},
		{"start with a policy", "always", func(s shop) { s.start("api", "web") }, []string{"shop: 2 containers started"}},
		{"stop", "", func(s shop) { s.stop("api", "web") }, []string{"shop: 2 containers stopped"}},
		{"stop, older Engine", "", func(s shop) {
			s.send("api", events.ActionKill, "signal=15")
			s.exit("api", "143")
			s.send("api", events.ActionStop)
		}, []string{"shop: 1 container stopped"}},
		{"stop with a signal of the image", "", func(s shop) {
			s.send("api", events.ActionKill, "signal=28")
			s.send("api", events.ActionStop)
			s.exit("api", "0")
		}, []string{"shop: 1 container stopped"}},
		{"slow stop", "", func(s shop) {
			s.stop("api")
			s.send("web", events.ActionKill, "signal=15")
			time.Sleep(10 * time.Second)
			s.send("web", events.ActionKill, "signal=9")
			s.send("web", events.ActionStop)
			s.exit("web", "137")
		}, []string{"shop: 2 containers stopped"}},
		{"down", "", func(s shop) { s.stop("api", "web"); s.destroy("api", "web", "job") },
			[]string{"shop: 3 containers stopped and removed"}},
		{"down, already stopped", "", func(s shop) { s.destroy("api", "web") }, []string{"shop: 2 containers removed"}},
		{"restart", "", func(s shop) {
			s.restart("api", "web")
			s.start("job")
			s.send("job", events.ActionRestart)
			s.exit("job", "0")
		}, []string{"shop: 2 containers restarted"}},
		{"up recreates one", "", func(s shop) {
			s.create("api+")
			s.stop("api")
			s.destroy("api")
			s.job()
			s.start("api+")
		}, []string{"shop: 1 container restarted"}},
		{"up recreates a stopped one", "", func(s shop) { s.create("api+"); s.destroy("api"); s.start("api+") },
			[]string{"shop: 1 container started"}},
		{"several at once", "", func(s shop) { s.start("api"); s.restart("web"); s.stop("cache"); s.destroy("job") },
			[]string{"shop: 1 container started, 1 restarted, 1 stopped, 1 removed"}},
		{"started and stopped again", "", func(s shop) { s.start("api"); s.stop("api") }, nil},
		{"created only", "", func(s shop) { s.create("api"); time.Sleep(activityCap) }, nil},
		{"up waits for a healthy service", "", func(s shop) {
			s.create("db", "api")
			s.start("db")
			time.Sleep(20 * time.Second)
			s.start("api")
		}, []string{"shop: 2 containers started"}},
		{"ends by itself", "", func(s shop) { s.exit("job", "0") }, nil},
		{"a service fails during up", "", func(s shop) {
			s.create("api", "web")
			s.start("api", "web")
			s.exit("api", "1")
		}, []string{"shop: 1 container started", "api failed (exit code 1)"}},
		{"the policy restarts it", "always", func(s shop) {
			for range 5 {
				s.exit("api", "0")
				s.start("api")
				time.Sleep(10 * time.Second)
			}
		}, nil},
		{"it ends, then compose start", "", func(s shop) { s.exit("api", "0"); time.Sleep(time.Minute); s.start("api") },
			[]string{"shop: 1 container started"}},
		{"it ends, then restart, with a policy", "on-failure", func(s shop) {
			s.exit("api", "0")
			calm()
			s.start("api")
			s.send("api", events.ActionRestart)
		}, []string{"shop: 1 container started"}},
		{"a loop stopped between attempts", "always", func(s shop) { s.exit("api", "0"); s.send("api", events.ActionStop) },
			[]string{"shop: 1 container stopped"}},
		{"a reload signal", "", func(s shop) { s.send("api", events.ActionKill, "signal=1") }, nil},
		{"compose run, a hook, standalone", "", func(s shop) {
			s.event("x", events.ActionStart, docker.ProjectLabel+"=shop", docker.OneoffLabel+"=True")
			s.event("y", events.ActionStart, docker.ProjectLabel+"=shop", docker.HookLabel+"=pre_start")
			s.event("z", events.ActionStart, docker.ProjectLabel+"=shop")
			s.event("v", events.ActionStart)
		}, nil},
		{"the connection breaks", "", func(s shop) { s.stop("api", "web"); s.Missed() }, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run(t, func(t *testing.T, b *bench) {
				b.docker.policy = tt.policy
				tt.do(shop{b, "shop"})
				calm()
				b.want(t, tt.want...)
			})
		})
	}
}

// What Berth does itself is no activity, nor are the events that arrive
// just after; what follows is.
func TestOwnWorkIsNoActivity(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		s := shop{b, "shop"}

		// Stop all, for longer than an activity waits. Somebody had just
		// started one of them.
		s.start("api")
		done := b.Acting("api", "web")
		s.stop("api")
		time.Sleep(time.Minute)
		s.stop("web")
		done()
		time.Sleep(ownGrace / 2)
		s.destroy("web")
		calm()
		b.want(t)

		up := scenarios.Run{ID: "1", Project: "shop", Action: "up-all"}
		b.RunStarted(up)
		s.create("web")
		s.start("api", "web")
		time.Sleep(time.Minute)
		b.RunEnded(scenarios.Done{RunID: "1", Run: up})
		s.job()
		s.restart("web")
		calm()
		b.want(t, "shop: project is up")

		// Cancelled, its stop goes on in Docker.
		stop := scenarios.Run{ID: "2", Project: "shop", Action: "stop"}
		b.RunStarted(stop)
		s.send("api", events.ActionKill, "signal=15")
		b.RunEnded(scenarios.Done{RunID: "2", Error: scenarios.ErrCancelled.Error(), Run: stop})
		time.Sleep(10 * time.Second)
		s.send("api", events.ActionStop)
		s.exit("api", "137")
		calm()
		b.want(t, "shop: project is up")

		// Another project was never Berth's.
		b.RunStarted(up)
		shop{b, "brokers"}.start("kafka")
		calm()
		b.RunEnded(scenarios.Done{RunID: "1", Error: "exit status 1", Run: up})
		time.Sleep(ownGrace + time.Millisecond)
		s.start("api")
		s.destroy("web")
		calm()
		b.want(t, "shop: 1 container started, 1 removed", "shop: Up all failed",
			"brokers: 1 container started", "shop: project is up")
	})
}

func TestActivityStaysInThePanel(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		s, other := shop{b, "shop"}, shop{b, "brokers"}
		check := func(unread int, news bool) {
			t.Helper()
			if st := b.State(); st.Unread != unread || st.News != news {
				t.Errorf("%d unread, news %v; want %d, %v", st.Unread, st.News, unread, news)
			}
		}
		check(0, false)
		s.start("api", "web")
		time.Sleep(time.Second)
		other.start("kafka")
		calm()
		b.want(t, "brokers: 1 container started", "shop: 2 containers started")
		check(0, true)
		if n := b.State().Items[1]; n.Kind != KindActivity || n.Project != "shop" || n.Problem || n.ContainerID != "" {
			t.Errorf("entry %+v", n)
		}
		if len(b.updates) != 2 || b.added() != 0 || len(b.desktop.sent) != 0 || len(b.docker.asked) != 0 {
			t.Errorf("updates %+v, sent %+v, inspected %v", b.updates, b.desktop.sent, b.docker.asked)
		}
		b.Seen()
		check(0, false)

		// The latest replaces the older one of its project, not a failure.
		s.exit("web", "1")
		settle()
		s.stop("api")
		calm()
		b.want(t, "shop: 1 container stopped", "web failed (exit code 1)", "brokers: 1 container started")
		check(1, true)
		b.Seen()

		// A run that ended well is news too, and no problem.
		b.RunEnded(scenarios.Done{RunID: "1", Run: scenarios.Run{ID: "1", Project: "shop", Action: "up-all"}})
		synctest.Wait()
		check(0, true)
		b.Clear()
		check(0, false)
	})
}

// An activity that does not calm down is reported anyway.
func TestActivityCap(t *testing.T) {
	run(t, func(t *testing.T, b *bench) {
		s := shop{b, "shop"}
		s.start("api")
		for range 14 {
			time.Sleep(2 * time.Second)
			s.restart("web")
		}
		b.want(t)
		time.Sleep(activityCap - 28*time.Second + time.Millisecond)
		synctest.Wait()
		b.want(t, "shop: 1 container started, 1 restarted")
	})
}
