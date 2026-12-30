package scenarios

import (
	"strings"
	"sync"
	"time"

	"github.com/YahorSviarchkou/berth/internal/compose"
)

// missingBudget bounds one MissingFiles call, as placeBudget does Place.
const missingBudget = 300 * time.Millisecond

// FileCheck tells which compose projects cannot come up any more, because
// their folder or a compose file is gone. Nothing is cached: the user may
// bring the files back at any time.
type FileCheck struct {
	budget time.Duration
	// check is compose.Project.CheckFiles; a field so tests can make it
	// hang.
	check func(compose.Project) error

	mu      sync.Mutex
	pending map[string]*fileAnswer
}

// fileAnswer is a check in progress; text holds once done is closed.
type fileAnswer struct {
	done chan struct{}
	text string
}

// NewFileCheck returns a FileCheck.
func NewFileCheck() *FileCheck {
	return &FileCheck{
		budget:  missingBudget,
		check:   compose.Project.CheckFiles,
		pending: map[string]*fileAnswer{},
	}
}

// MissingFiles says for each of ps, in order, what a run of it would miss,
// or "" when its files are there. It waits at most the budget in all; a
// file system that has not answered by then, such as a hung network mount,
// counts as fine. A stat cannot be cancelled, so at most one check per
// project runs at a time.
func (c *FileCheck) MissingFiles(ps []compose.Project) []string {
	answers := make([]*fileAnswer, len(ps))
	c.mu.Lock()
	for i, p := range ps {
		key := p.WorkingDir + "\x00" + strings.Join(p.ConfigFiles, "\x00")
		a := c.pending[key]
		if a == nil {
			a = &fileAnswer{done: make(chan struct{})}
			c.pending[key] = a
			go func() {
				if err := c.check(p); err != nil {
					a.text = err.Error()
				}
				c.mu.Lock()
				delete(c.pending, key)
				c.mu.Unlock()
				close(a.done)
			}()
		}
		answers[i] = a
	}
	c.mu.Unlock()

	timer := time.NewTimer(c.budget)
	defer timer.Stop()
	expired := false
	out := make([]string, len(ps))
	for i, a := range answers {
		if !expired {
			select {
			case <-a.done:
			case <-timer.C:
				expired = true
			}
		}
		// The budget may have run out on another project's files.
		select {
		case <-a.done:
			out[i] = a.text
		default:
		}
	}
	return out
}
