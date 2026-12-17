package scenarios

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlace(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	mkdir := func(parts ...string) string {
		t.Helper()
		p := filepath.Join(append([]string{home}, parts...)...)
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}
	projects := mkdir("GolandProjects", "Nobu")
	custody := mkdir("GolandProjects", "Nobu", "nobu-custody")
	mkdir("GolandProjects", "Nobu", "nobu-custody", ".git")
	api := mkdir("GolandProjects", "Nobu", "nobu-custody", "services", "api")
	platform := mkdir("GolandProjects", "Nobu", "nobu-platform")
	mkdir("GolandProjects", "Nobu", "nobu-platform", ".git")
	orchestrator := mkdir("GolandProjects", "Nobu", "nobu-platform", "orchestrator-svc")
	// A worktree or submodule has a .git file.
	worktree := mkdir("GolandProjects", "Nobu", "nobu-wt")
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: ../x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loose := mkdir("scratch", "demo", "app")
	// A dotfiles repository in home is never taken.
	mkdir(".git")
	deep := mkdir("a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l")
	mkdir("a", ".git")

	tests := []struct {
		name string
		dir  string
		want Placement
	}{
		{"the repository itself", custody, Placement{Repo: custody, Parent: projects, InRepo: true}},
		{"below a repository", api, Placement{Repo: custody, Parent: projects, InRepo: true}},
		{"compose in a subfolder", orchestrator, Placement{Repo: platform, Parent: projects, InRepo: true}},
		{"a .git file", worktree, Placement{Repo: worktree, Parent: projects, InRepo: true}},
		{"no repository", loose, Placement{Repo: filepath.Join(home, "scratch", "demo"), Parent: filepath.Join(home, "scratch")}},
		{"deeper than the bound", deep, Placement{Repo: filepath.Dir(deep), Parent: filepath.Dir(filepath.Dir(deep))}},
		{"home itself", home, Placement{Repo: root, Parent: filepath.Dir(root)}},
		{"relative", "rel/dir", Placement{}},
		{"unknown", "", Placement{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.want.Dir = tt.dir
			if got := place(tt.dir, home); got != tt.want {
				t.Errorf("place(%s) =\n%+v, want\n%+v", tt.dir, got, tt.want)
			}
		})
	}
}

func TestFoldersCache(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(repo, "svc"), 0o700); err != nil {
		t.Fatal(err)
	}
	f := NewFolders(root)
	dir := filepath.Join(repo, "svc")
	if got := f.Place([]string{dir})[0]; got.InRepo {
		t.Fatalf("no .git yet: %+v", got)
	}
	// Read once per session: a .git made later is not seen.
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	got := f.Place([]string{dir, repo})
	if got[0].InRepo || !got[1].InRepo || got[1].Repo != repo {
		t.Errorf("Place = %+v", got)
	}
}
