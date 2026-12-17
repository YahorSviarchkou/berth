package apps

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Bounds of the Dockerfile scan: how deep below the build context it goes,
// how many folder entries it reads in all, and how many Dockerfiles it
// returns.
const (
	scanDepth   = 2
	scanEntries = 5000
	scanResults = 200
)

// skipDirs are folders that hold dependencies or tool state, not the
// project's own Dockerfiles. Hidden folders (.git, .venv, .idea) are
// skipped too.
var skipDirs = []string{"node_modules", "vendor", "bower_components", "__pycache__", "venv", "target"}

// DockerfileChoice is one Dockerfile the run form offers.
type DockerfileChoice struct {
	// Path is absolute; Rel is relative to the build context with forward
	// slashes, or the absolute path when the file is outside it.
	Path string `json:"path"`
	Rel  string `json:"rel"`
	// Outside says the file is not under the build context: docker builds
	// it, but the form says so.
	Outside bool `json:"outside"`
}

// DockerfileChoices are the Dockerfiles of a build context.
type DockerfileChoices struct {
	Files []DockerfileChoice `json:"files"`
	// Truncated says the scan stopped at its bounds before it saw
	// everything.
	Truncated bool `json:"truncated"`
}

// FindDockerfiles lists the Dockerfiles (by IsDockerfileName) in the
// folder dir and in its subfolders up to scanDepth levels down, without
// hidden folders, dependency folders or symbolic links, and only regular
// files. The ones in dir come first, then by path. current, the app's
// Dockerfile when it has one, is always among them, marked Outside when it
// is not under dir.
func FindDockerfiles(dir, current string) (DockerfileChoices, error) {
	return findDockerfiles(dir, current, scanEntries, readDirN)
}

// readDirN reads at most n entries of dir, in directory order: a folder of
// millions of files costs no more than n.
func readDirN(dir string, n int) ([]fs.DirEntry, error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	entries, err := f.ReadDir(n)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return entries, err
}

func findDockerfiles(dir, current string, budget int, readDir func(string, int) ([]fs.DirEntry, error)) (DockerfileChoices, error) {
	if !filepath.IsAbs(dir) {
		return DockerfileChoices{}, fmt.Errorf("the build context %s is not an absolute path", dir)
	}
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return DockerfileChoices{}, fmt.Errorf("build context folder not found: %s", dir)
	}
	out := DockerfileChoices{Files: []DockerfileChoice{}}
	read := 0
	type level struct {
		dir   string
		depth int
	}
	queue := []level{{dir, 0}}
	for len(queue) > 0 && !out.Truncated {
		l := queue[0]
		queue = queue[1:]
		// One more than the budget left tells a folder that ends right at
		// the budget from one cut short.
		entries, err := readDir(l.dir, budget-read+1)
		if err != nil && len(entries) == 0 {
			// An unreadable subfolder is skipped; the context itself was
			// checked above.
			continue
		}
		for _, e := range entries {
			if read++; read > budget || len(out.Files) >= scanResults {
				out.Truncated = true
				break
			}
			name := e.Name()
			// DirEntry types come from lstat: a link is neither a folder
			// nor a regular file, so links are never followed.
			switch {
			case e.IsDir():
				if l.depth < scanDepth && !strings.HasPrefix(name, ".") && !slices.Contains(skipDirs, name) {
					queue = append(queue, level{filepath.Join(l.dir, name), l.depth + 1})
				}
			case e.Type().IsRegular() && IsDockerfileName(name):
				out.Files = append(out.Files, choice(dir, filepath.Join(l.dir, name)))
			}
		}
	}
	slices.SortFunc(out.Files, func(a, b DockerfileChoice) int {
		return cmp.Or(cmp.Compare(strings.Count(a.Rel, "/"), strings.Count(b.Rel, "/")), cmp.Compare(a.Rel, b.Rel))
	})
	if current != "" && filepath.IsAbs(current) {
		current = filepath.Clean(current)
		if !slices.ContainsFunc(out.Files, func(c DockerfileChoice) bool { return c.Path == current }) {
			out.Files = append(out.Files, choice(dir, current))
		}
	}
	return out, nil
}

// choice describes the Dockerfile at path against the build context dir.
func choice(dir, path string) DockerfileChoice {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return DockerfileChoice{Path: path, Rel: path, Outside: true}
	}
	return DockerfileChoice{Path: path, Rel: filepath.ToSlash(rel)}
}
