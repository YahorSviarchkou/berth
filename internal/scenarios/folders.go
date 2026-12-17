package scenarios

import (
	"os"
	"path/filepath"
	"sync"
)

// maxRepoDepth bounds the walk from an item's folder up to its repository.
const maxRepoDepth = 10

// Placement is where the Projects screen's folder view puts an item whose
// folder is Dir: under Parent, the folder that holds the repositories,
// then under Repo. Repo is the nearest folder from Dir up that has .git
// (InRepo); without one, Repo is Dir's parent and Parent its parent. An
// item without an absolute folder gets an empty Repo and goes to Other.
type Placement struct {
	Dir    string `json:"dir"`
	Repo   string `json:"repo"`
	Parent string `json:"parent"`
	InRepo bool   `json:"inRepo"`
}

// Folders places items by their folders, reading each folder once per
// session: a repository does not move while Berth runs, and the screen
// asks again whenever its list changes.
type Folders struct {
	home string

	mu    sync.Mutex
	cache map[string]Placement
}

// NewFolders returns Folders that never look in home or above it; an
// empty home stops only at the filesystem root.
func NewFolders(home string) *Folders {
	if home != "" {
		home = filepath.Clean(home)
	}
	return &Folders{home: home, cache: map[string]Placement{}}
}

// Place returns the placement of each of dirs, in order.
func (f *Folders) Place(dirs []string) []Placement {
	out := make([]Placement, len(dirs))
	for i, d := range dirs {
		f.mu.Lock()
		p, ok := f.cache[d]
		f.mu.Unlock()
		if !ok {
			p = place(d, f.home)
			f.mu.Lock()
			f.cache[d] = p
			f.mu.Unlock()
		}
		out[i] = p
	}
	return out
}

// place finds dir's repository: the nearest folder from dir up, at most
// maxRepoDepth levels, that has .git, a folder or, in a worktree or a
// submodule, a file. Home and the filesystem root are never taken, so a
// dotfiles repository in home does not swallow every project.
func place(dir, home string) Placement {
	p := Placement{Dir: dir}
	if !filepath.IsAbs(dir) {
		return p
	}
	dir = filepath.Clean(dir)
	for d, n := dir, 0; n < maxRepoDepth; n++ {
		parent := filepath.Dir(d)
		if d == home || parent == d {
			break
		}
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			p.Repo, p.Parent, p.InRepo = d, parent, true
			return p
		}
		d = parent
	}
	p.Repo = filepath.Dir(dir)
	p.Parent = filepath.Dir(p.Repo)
	return p
}
