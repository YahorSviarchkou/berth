package scenarios

import (
	"os"
	"path/filepath"
	"sync"
	"time"
)

// maxRepoDepth bounds the walk from an item's folder up to its repository.
const maxRepoDepth = 10

// Placement is where the Projects screen's folder view puts an item whose
// folder is Dir: under Parent, the folder that holds the repositories,
// then under Repo. Repo is the nearest folder from Dir up that has .git
// (InRepo); without one, Repo is Dir's parent and Parent its parent. Home
// and the filesystem root are never a Repo: when Dir's parent is one,
// Dir itself is the Repo and Parent is empty. An item whose folder is not
// absolute, or is home or the root itself, gets an empty Repo and goes to
// Other. Pending marks a folder the file system has not answered for in
// time: Other for now, placed when asked again.
type Placement struct {
	Dir     string `json:"dir"`
	Repo    string `json:"repo"`
	Parent  string `json:"parent"`
	InRepo  bool   `json:"inRepo"`
	Pending bool   `json:"pending"`
}

// placeBudget bounds one Place call: a hung network mount must not hold
// the Projects screen.
const placeBudget = 300 * time.Millisecond

// Folders places items by their folders, reading each folder once per
// session: a repository does not move while Berth runs, and the screen
// asks again whenever its list changes.
type Folders struct {
	home   string
	budget time.Duration
	// stat reports whether a path exists; a field so tests can make it
	// hang.
	stat func(string) error

	mu      sync.Mutex
	cache   map[string]Placement
	pending map[string]chan struct{}
}

// NewFolders returns Folders that never look in home or above it; an
// empty home stops only at the filesystem root.
func NewFolders(home string) *Folders {
	if home != "" {
		home = filepath.Clean(home)
	}
	return &Folders{
		home:    home,
		budget:  placeBudget,
		stat:    func(p string) error { _, err := os.Stat(p); return err },
		cache:   map[string]Placement{},
		pending: map[string]chan struct{}{},
	}
}

// Place returns the placement of each of dirs, in order, waiting at most
// the budget for the file system in all. Each folder is walked in its own
// goroutine, at most one per folder at a time, which ends when the file
// system answers: a stat cannot be cancelled, so a walk that outlives the
// call finishes into the cache for the next one.
// TODO(linux): check with an autofs or NFS mount that is down that the
// Projects screen still opens within the budget.
func (f *Folders) Place(dirs []string) []Placement {
	// Every walk starts first, so one hung folder does not use up the
	// budget of the others.
	waits := make([]chan struct{}, len(dirs))
	f.mu.Lock()
	for i, d := range dirs {
		if _, ok := f.cache[d]; ok {
			continue
		}
		if f.pending[d] == nil {
			f.pending[d] = make(chan struct{})
			go f.walk(d, f.pending[d])
		}
		waits[i] = f.pending[d]
	}
	f.mu.Unlock()

	timer := time.NewTimer(f.budget)
	defer timer.Stop()
	expired := false
	out := make([]Placement, len(dirs))
	for i, d := range dirs {
		if w := waits[i]; w != nil && !expired {
			select {
			case <-w:
			case <-timer.C:
				expired = true
			}
		}
		f.mu.Lock()
		p, ok := f.cache[d]
		f.mu.Unlock()
		if !ok {
			p = Placement{Dir: d, Pending: true}
		}
		out[i] = p
	}
	return out
}

func (f *Folders) walk(dir string, done chan struct{}) {
	p := place(dir, f.home, f.stat)
	f.mu.Lock()
	f.cache[dir] = p
	delete(f.pending, dir)
	f.mu.Unlock()
	close(done)
}

// place finds dir's repository: the nearest folder from dir up, at most
// maxRepoDepth levels, that has .git, a folder or, in a worktree or a
// submodule, a file. Home and the filesystem root are never taken, so a
// dotfiles repository in home does not swallow every project.
func place(dir, home string, stat func(string) error) Placement {
	p := Placement{Dir: dir}
	if !filepath.IsAbs(dir) {
		return p
	}
	dir = filepath.Clean(dir)
	never := func(d string) bool { return d == home || filepath.Dir(d) == d }
	if never(dir) {
		return p
	}
	for d, n := dir, 0; n < maxRepoDepth && !never(d); n++ {
		if stat(filepath.Join(d, ".git")) == nil {
			p.Repo, p.Parent, p.InRepo = d, filepath.Dir(d), true
			return p
		}
		d = filepath.Dir(d)
	}
	if parent := filepath.Dir(dir); never(parent) {
		p.Repo = dir
	} else {
		p.Repo, p.Parent = parent, filepath.Dir(parent)
	}
	return p
}
