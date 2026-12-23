package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// nodwyn app starts the console in the repository it was run in, from any
// folder of it, and in none where a task could not work: a home directory kept
// in git is not a project.
func TestLaunchFolderIsTheRepositoryAround(t *testing.T) {
	root := config.CanonicalPath(t.TempDir())
	home := filepath.Join(root, "home")
	t.Setenv("HOME", home)
	paths := config.PathsUnder(filepath.Join(root, "config"), filepath.Join(root, "data"))
	repo := filepath.Join(home, "project")
	must.MkdirAll(t, filepath.Join(repo, ".git"), 0o755)
	must.MkdirAll(t, filepath.Join(repo, "a", "b"), 0o755)
	must.MkdirAll(t, filepath.Join(root, "plain"), 0o755)
	for _, c := range []struct{ in, want string }{
		{repo, repo},
		{filepath.Join(repo, "a", "b"), repo},
		{filepath.Join(root, "plain"), ""},
		{home, ""},
	} {
		t.Chdir(c.in)
		if got := launchFolder(paths); got != c.want {
			t.Errorf("started in %s: %q, want %q", c.in, got, c.want)
		}
	}
	must.MkdirAll(t, filepath.Join(home, ".git"), 0o755)
	t.Chdir(home)
	if got := launchFolder(paths); got != "" {
		t.Errorf("a home directory in git was taken: %q", got)
	}
	if _, err := os.Stat(paths.ConfigDir); !os.IsNotExist(err) {
		t.Errorf("looking made nodwyn's directory: %v", err)
	}
}
