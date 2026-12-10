package prim

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/test/fakes/must"
)

// A turn's checkpoint puts back what the turn deleted, changed and added,
// tracked or not, and leaves the person's index, what git ignores and the
// branch alone; the undo is kept too, so it can be undone.
func TestACheckpointPutsTheWorkspaceBack(t *testing.T) {
	root, _ := gitRepo(t)
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	must.WriteFile(t, filepath.Join(root, ".gitignore"), []byte("build/\n"), 0o644)
	must.WriteFile(t, filepath.Join(root, "draft.md"), []byte("untracked draft\n"), 0o644)
	must.WriteFile(t, filepath.Join(root, "plants.txt"), []byte("tomato\nstaged basil\n"), 0o600)
	git("add", "plants.txt")
	must.MkdirAll(t, filepath.Join(root, "build"), 0o755)
	must.WriteFile(t, filepath.Join(root, "build", "out"), []byte("ignored\n"), 0o644)
	staged, head := git("diff", "--cached"), git("rev-parse", "HEAD")

	o := DefaultOptions(root)
	ref := CheckpointRef("s1", 7)
	commit, err := TakeCheckpoint(context.Background(), o, ref, "before turn 7")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Checkpoint(context.Background(), o, ref); err != nil || got != commit {
		t.Fatalf("the ref resolves to %q (%v), want %q", got, err, commit)
	}
	if git("diff", "--cached") != staged {
		t.Fatal("taking a checkpoint changed the index")
	}

	// The turn: a deletion, a change, new files in a new folder, and the
	// ignored output rebuilt.
	must.WriteFile(t, filepath.Join(root, "plants.txt"), []byte("wiped\n"), 0o600)
	if err := os.Remove(filepath.Join(root, "draft.md")); err != nil {
		t.Fatal(err)
	}
	must.MkdirAll(t, filepath.Join(root, "gen", "deep"), 0o755)
	must.WriteFile(t, filepath.Join(root, "gen", "deep", "new.go"), []byte("package gen\n"), 0o644)
	must.WriteFile(t, filepath.Join(root, "build", "out"), []byte("rebuilt\n"), 0o644)

	changed, err := RestoreCheckpoint(context.Background(), o, commit, CheckpointRef("s1", 9)+"-undo", "before the undo")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(changed)
	if strings.Join(changed, " ") != "draft.md gen/deep/new.go plants.txt" {
		t.Fatalf("changed %v", changed)
	}
	for path, want := range map[string]string{"plants.txt": "tomato\nstaged basil\n", "draft.md": "untracked draft\n", "build/out": "rebuilt\n"} {
		if got, _ := os.ReadFile(filepath.Join(root, path)); string(got) != want {
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "gen")); !os.IsNotExist(err) {
		t.Errorf("the folder the turn made is still there: %v", err)
	}
	if git("diff", "--cached") != staged || git("rev-parse", "HEAD") != head {
		t.Fatal("the undo changed the index or the branch")
	}
	// The undo was kept: its checkpoint has what the turn wrote.
	kept, err := Checkpoint(context.Background(), o, CheckpointRef("s1", 9)+"-undo")
	if err != nil {
		t.Fatal(err)
	}
	if got := git("show", kept+":gen/deep/new.go"); got != "package gen\n" {
		t.Fatalf("the kept state holds %q", got)
	}
}

// Checkpoints older than two weeks go, whichever session made them; newer
// ones stay.
func TestOldCheckpointsArePruned(t *testing.T) {
	root, _ := gitRepo(t)
	o := DefaultOptions(root)
	first, second := CheckpointRef("s0", 1), CheckpointRef("s1", 2)
	for _, ref := range []string{first, second} {
		if _, err := TakeCheckpoint(context.Background(), o, ref, "turn"); err != nil {
			t.Fatal(err)
		}
	}
	// Seen three weeks later, both are old; seen now, neither is.
	if n, err := PruneCheckpoints(context.Background(), o, time.Now()); err != nil || n != 0 {
		t.Fatalf("pruned %d (%v) of two new checkpoints", n, err)
	}
	if n, err := PruneCheckpoints(context.Background(), o, time.Now().Add(21*24*time.Hour)); err != nil || n != 2 {
		t.Fatalf("pruned %d (%v) of two old checkpoints", n, err)
	}
	for _, ref := range []string{first, second} {
		if _, err := Checkpoint(context.Background(), o, ref); err == nil {
			t.Fatalf("%s is still there", ref)
		}
	}
}
