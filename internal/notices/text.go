package notices

import (
	"fmt"
	"strings"
	"time"

	"github.com/YahorSviarchkou/berth/internal/scenarios"
)

// maxName cuts scenario names, which the user can make as long as they like.
const maxName = 40

// RunEnded takes the end of a run started in Berth. A cancelled one, and a
// stop or a removal that worked, are no news: the user asked for it, and the
// frontend confirms it with a toast (settle in scenarios.svelte.ts, which
// goes by the same actions).
func (s *Service) RunEnded(d scenarios.Done) {
	run := d.Run
	s.mu.Lock()
	s.endLocked(projectKey(run.Project))
	s.mu.Unlock()
	if d.Error == scenarios.ErrCancelled.Error() || d.Error == "" && takesDown(run.Action) {
		return
	}
	e := &entry{
		Notice: Notice{
			Kind:    KindRun,
			Problem: d.Error != "",
			Text:    runText(run, d.Error != ""),
			Project: run.Project,
			RunID:   run.ID,
		},
		subject: "run-" + run.Project,
	}
	s.mu.Lock()
	s.addLocked(e, time.Now(), false)
	s.mu.Unlock()
	// Run shows it: asking for the focus here could wait for a main thread
	// that waits for this run to end, on shutdown.
	s.poke()
}

// takesDown reports whether a run of action stops or removes, rather than
// builds or brings up.
func takesDown(action string) bool {
	switch action {
	case "stop", scenarios.AppStop, scenarios.AppRemove:
		return true
	}
	return false
}

// runText says how a run ended, without its error, which can quote output.
// takesDown actions only get here when they failed.
func runText(run scenarios.Run, failed bool) string {
	name := run.Name
	if r := []rune(name); len(r) > maxName {
		name = string(r[:maxName-1]) + "…"
	}
	var done, bad string
	switch run.Action {
	case "up":
		done, bad = name+" is up", name+" failed to come up"
	case "stop":
		bad = name + " failed to stop"
	case "up-all":
		done, bad = "project is up", "Up all failed"
	case scenarios.AppUp:
		done, bad = "built and started", "Build & Run failed"
	case scenarios.AppRebuild:
		done, bad = "rebuilt and restarted", "Rebuild & restart failed"
	case scenarios.AppBuild:
		done, bad = "image built", "image build failed"
	case scenarios.AppRunImage, scenarios.AppStart:
		done, bad = "started", "failed to start"
	case scenarios.AppStop:
		bad = "failed to stop"
	case scenarios.AppRemove:
		bad = "failed to remove"
	default:
		done, bad = "done", "failed"
	}
	if failed {
		return run.Project + ": " + bad
	}
	return run.Project + ": " + done
}

// containersText says what happened to members, the containers of one
// entry.
func containersText(kind Kind, project string, members []member) string {
	if kind == KindUnhealthy {
		if len(members) == 1 {
			return members[0].name + " is unhealthy"
		}
		return fmt.Sprintf("%s: %d containers are unhealthy", project, len(members))
	}
	if len(members) == 1 {
		m := members[0]
		switch {
		case m.oom && m.failures == 1:
			return m.name + " ran out of memory"
		case m.oom:
			return fmt.Sprintf("%s failed %d times (out of memory)", m.name, m.failures)
		case m.failures == 1:
			return fmt.Sprintf("%s failed (exit code %d)", m.name, m.code)
		}
		return fmt.Sprintf("%s failed %d times (exit code %d)", m.name, m.failures, m.code)
	}
	text := fmt.Sprintf("%s: %d containers failed", project, len(members))
	total := 0
	for _, m := range members {
		total += m.failures
	}
	if total > len(members) {
		text += fmt.Sprintf(", %d times in all", total)
	}
	return text
}

// memberNames lists the containers of a group for the body of its desktop
// notification; a single one is named in the title.
func memberNames(members []member) string {
	if len(members) < 2 {
		return ""
	}
	names := make([]string, len(members))
	for i, m := range members {
		names[i] = m.name
	}
	return strings.Join(names, ", ")
}
