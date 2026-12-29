package prim

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"

	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// landRig is a repository with a bare remote its main tracks, a clean
// checkout of main (the person's), and a worktree on nodwyn/task made from
// main, as a session's is; land runs (git-land ...) in the worktree.
type landRig struct {
	t                  *testing.T
	remote, repo, tree string
	base               string
	in                 *scheme.Interp
}

func newLandRig(t *testing.T) *landRig {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	r := &landRig{t: t, remote: filepath.Join(dir, "remote.git"), repo: filepath.Join(dir, "repo"), tree: filepath.Join(dir, "repo", ".nodwyn", "worktrees", "task")}
	r.git(dir, "init", "-q", "--bare", "-b", "main", r.remote)
	r.git(dir, "clone", "-q", r.remote, r.repo)
	// The identity is the repository's own, as git-land runs git with the
	// session's environment.
	r.git(r.repo, "config", "user.name", "t")
	r.git(r.repo, "config", "user.email", "t@t")
	r.write(r.repo, "app.txt", "one\ntwo\nthree\n")
	r.git(r.repo, "add", "-A")
	r.git(r.repo, "commit", "-q", "-m", "base")
	r.git(r.repo, "push", "-q", "origin", "main")
	r.base = r.git(r.repo, "rev-parse", "HEAD")
	r.git(r.repo, "worktree", "add", "-q", "-b", "nodwyn/task", r.tree, "main")
	o := DefaultOptions(r.tree)
	o.Worktree = &Worktree{Repository: r.repo, Branch: "nodwyn/task", Base: "main", BaseCommit: r.base}
	r.in = scheme.New()
	if err := Register(r.in, o); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *landRig) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *landRig) write(dir, name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *landRig) land(message string) (string, error) {
	v, err := r.in.EvalString(context.Background(), `(git-land `+scheme.Write(scheme.Str(message))+`)`)
	return v.S, err
}

// git-land commits the session's change with the message given, pushes it
// to main's upstream and fast-forwards the person's clean checkout of main:
// the one step "commit and push to main" took 34 messages to ask for in the
// local sessions, done by hand each time (ADR 34, amended 2026-10-05).
func TestGitLandCommitsPushesAndMovesMain(t *testing.T) {
	r := newLandRig(t)
	r.write(r.tree, "app.txt", "one\n2\nthree\n")
	r.write(r.tree, "new.txt", "new\n")
	r.write(r.tree, ".env", "TOKEN=secret-value\n")
	got, err := r.land("Two is a digit\n\nThe list reads better.")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"committed", "Two is a digit", "left out, as files fs-read refuses: .env", "pushed 1 commit(s) to origin main", "fast-forwarded"} {
		if !strings.Contains(got, want) {
			t.Errorf("the answer lacks %q:\n%s", want, got)
		}
	}
	head := r.git(r.tree, "rev-parse", "HEAD")
	if remote := r.git(r.repo, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(remote, head) {
		t.Fatalf("the remote's main is %q, want %s", remote, head)
	}
	if local := r.git(r.repo, "rev-parse", "main"); local != head {
		t.Fatalf("the local main is %s, want %s", local, head)
	}
	if b, _ := os.ReadFile(filepath.Join(r.repo, "app.txt")); string(b) != "one\n2\nthree\n" {
		t.Fatalf("the person's checkout was not fast-forwarded: %q", b)
	}
	if files := r.git(r.tree, "show", "--name-only", "--format=", "HEAD"); strings.Contains(files, ".env") || !strings.Contains(files, "new.txt") {
		t.Fatalf("committed: %s", files)
	}
	// Nothing left to land.
	if got, err := r.land(""); err != nil || !strings.Contains(got, "nothing to land") {
		t.Fatalf("again: %q %v", got, err)
	}
}

// When main moved on the remote, the session's commits are rebased onto it;
// a conflict stops with the files named, nothing pushed, and once the model
// resolves it, git-land goes on and lands.
func TestGitLandRebasesAndStopsOnAConflict(t *testing.T) {
	r := newLandRig(t)
	other := filepath.Join(filepath.Dir(r.repo), "other")
	r.git(filepath.Dir(r.repo), "clone", "-q", r.remote, other)
	r.write(other, "app.txt", "one\nTWO\nthree\n")
	r.git(other, "commit", "-qam", "upper case two")
	r.git(other, "push", "-q", "origin", "main")
	r.write(r.tree, "app.txt", "one\n2\nthree\n")
	_, err := r.land("Two is a digit")
	if err == nil || !strings.Contains(err.Error(), "conflict in: app.txt") || !strings.Contains(err.Error(), "nothing was pushed") {
		t.Fatalf("a conflict: %v", err)
	}
	if remote := r.git(r.repo, "ls-remote", "origin", "refs/heads/main"); strings.HasPrefix(remote, r.git(r.tree, "rev-parse", "nodwyn/task")) {
		t.Fatal("pushed through a conflict")
	}
	// Markers left in: it says so and goes on with nothing.
	if _, err := r.land(""); err == nil || !strings.Contains(err.Error(), "still has conflict markers") {
		t.Fatalf("markers left: %v", err)
	}
	r.write(r.tree, "app.txt", "one\nTWO, or 2\nthree\n")
	got, err := r.land("")
	if err != nil || !strings.Contains(got, "pushed") {
		t.Fatalf("after resolving: %q %v", got, err)
	}
	log := r.git(r.repo, "log", "--format=%s", "origin/main")
	if !strings.HasPrefix(log, "Two is a digit\nupper case two\nbase") {
		t.Fatalf("the remote's history:\n%s", log)
	}
}

// What leaves is scanned: a change holding a credential-shaped text is not
// pushed. A session with no worktree of its own has nothing to land with
// it, and changes to commit need a message.
func TestGitLandRefusesWhatItMustNot(t *testing.T) {
	r := newLandRig(t)
	r.write(r.tree, "config.txt", "key = sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789\n")
	if _, err := r.land("Add the key"); err == nil || !strings.Contains(err.Error(), "nothing was pushed") {
		t.Fatalf("a credential: %v", err)
	}
	if remote := r.git(r.repo, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(remote, r.base) {
		t.Fatal("the credential was pushed")
	}
	r.write(r.tree, "plain.txt", "x\n")
	if _, err := r.land(""); err == nil || !strings.Contains(err.Error(), "give the commit message") {
		t.Fatalf("no message: %v", err)
	}
	in := scheme.New()
	if err := Register(in, DefaultOptions(r.tree)); err != nil {
		t.Fatal(err)
	}
	if _, ok := in.Lookup("git-land"); ok {
		t.Fatal("git-land is offered to a session with no worktree of its own")
	}
}

// A refused file someone already staged (a git add -A through the shell) is
// not committed: the commit takes the whole index, so it is taken out of it
// first.
func TestGitLandLeavesAStagedRefusedFileOut(t *testing.T) {
	r := newLandRig(t)
	r.write(r.tree, ".env", "TOKEN=secret-value\n")
	r.write(r.tree, "a.txt", "a\n")
	r.git(r.tree, "add", "-A", "-f")
	got, err := r.land("Add a")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "left out, as files fs-read refuses: .env") {
		t.Fatalf("the answer: %s", got)
	}
	if files := r.git(r.tree, "show", "--name-only", "--format=", "HEAD"); files != "a.txt" {
		t.Fatalf("committed: %s", files)
	}
	if tree := r.git(r.repo, "ls-tree", "-r", "--name-only", "origin/main"); strings.Contains(tree, ".env") {
		t.Fatalf("the refused file reached the remote: %s", tree)
	}
}

// A file named like a pattern is only itself: git took the names as globs,
// so taking a refused file named id_* out of the index took id_map.py, a
// source file, with it, and it was silently not committed.
func TestGitLandTakesNamesLiterally(t *testing.T) {
	r := newLandRig(t)
	r.write(r.tree, "id_*", "key\n")
	r.write(r.tree, "id_map.py", "MAP = {}\n")
	r.git(r.tree, "add", "-A", "-f")
	if _, err := r.land("Add the id map"); err != nil {
		t.Fatal(err)
	}
	if files := r.git(r.tree, "show", "--name-only", "--format=", "HEAD"); files != "id_map.py" {
		t.Fatalf("committed: %q", files)
	}
}

// A staged rename lands as one: git status gives its two paths in one record
// unless asked not to, and the second path read as a record of its own.
func TestGitLandLandsAStagedRename(t *testing.T) {
	r := newLandRig(t)
	r.git(r.tree, "mv", "app.txt", "renamed.txt")
	if _, err := r.land("Rename the app file"); err != nil {
		t.Fatal(err)
	}
	if files := r.git(r.tree, "show", "--name-only", "--no-renames", "--format=", "HEAD"); files != "app.txt\nrenamed.txt" {
		t.Fatalf("committed: %q", files)
	}
}

// The person's checkout of main is moved only when it is clean.
func TestGitLandLeavesADirtyCheckoutAlone(t *testing.T) {
	r := newLandRig(t)
	r.write(r.repo, "app.txt", "one\ntwo\nthree\nmine\n")
	r.write(r.tree, "new.txt", "new\n")
	got, err := r.land("A new file")
	if err != nil || !strings.Contains(got, "has changes of its own") {
		t.Fatalf("%q %v", got, err)
	}
	if local := r.git(r.repo, "rev-parse", "main"); local != r.base {
		t.Fatal("a dirty checkout's main moved")
	}
}

func TestGitLandKeepsIgnoredFileInBaseCheckout(t *testing.T) {
	r := newLandRig(t)
	r.write(r.repo, ".git/info/exclude", "output.txt\n")
	r.write(r.repo, "output.txt", "personal copy")
	r.write(r.tree, "output.txt", "task copy")
	r.git(r.tree, "add", "-f", "output.txt")
	r.git(r.tree, "commit", "-qm", "Track output")

	result, err := r.land("Publish changes")
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(r.repo, "output.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "personal copy" {
		t.Fatalf("git-land replaced the ignored file in the main checkout with %q: %s", got, result)
	}
}

// git-land refused a core.hooksPath inside the worktree only on a first
// landing: one that went on with a rebase it had stopped skipped the check,
// and its commits ran the hooks the model wrote. Nor was a path inside the
// person's checkout refused, where the fast-forward puts the model's hooks
// before git runs them there. Both are refused before anything runs.
func TestGitLandRunsNoHookTheModelCouldHaveWritten(t *testing.T) {
	t.Run("a resumed rebase", func(t *testing.T) {
		r := newLandRig(t)
		other := filepath.Join(filepath.Dir(r.repo), "other")
		r.git(filepath.Dir(r.repo), "clone", "-q", r.remote, other)
		r.write(other, "app.txt", "one\nTWO\nthree\n")
		r.git(other, "commit", "-qam", "upper case two")
		r.git(other, "push", "-q", "origin", "main")
		r.write(r.tree, "app.txt", "one\n2\nthree\n")
		if _, err := r.land("Two is a digit"); err == nil || !strings.Contains(err.Error(), "conflict") {
			t.Fatalf("the first landing: %v", err)
		}
		r.git(r.repo, "config", "core.hooksPath", ".hooks")
		marker := writeHooks(t, r.tree, r.repo)
		r.write(r.tree, "app.txt", "one\nTWO, or 2\nthree\n")
		if _, err := r.land(""); err == nil || !strings.Contains(err.Error(), "core.hooksPath") {
			t.Fatalf("the resumed landing: %v", err)
		}
		if b, err := os.ReadFile(marker); err == nil {
			t.Fatalf("hooks ran: %s", b)
		}
	})
	t.Run("the person's checkout", func(t *testing.T) {
		r := newLandRig(t)
		r.git(r.repo, "config", "core.hooksPath", filepath.Join(r.repo, ".hooks"))
		marker := writeHooks(t, r.tree, r.repo)
		if _, err := r.land("Add hooks"); err == nil || !strings.Contains(err.Error(), "the repository's checkout") {
			t.Fatalf("landing: %v", err)
		}
		if b, err := os.ReadFile(marker); err == nil {
			t.Fatalf("hooks ran: %s", b)
		}
	})
}

// writeHooks writes hooks in tree's .hooks that say they ran in a file
// beside repo, and returns its path.
func writeHooks(t *testing.T, tree, repo string) string {
	t.Helper()
	marker := filepath.Join(filepath.Dir(repo), "RAN")
	must.MkdirAll(t, filepath.Join(tree, ".hooks"), 0o755)
	for _, h := range []string{"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit", "post-rewrite", "post-checkout", "post-merge", "pre-push", "reference-transaction"} {
		must.WriteFile(t, filepath.Join(tree, ".hooks", h), []byte("#!/bin/sh\necho "+h+" >> "+marker+"\n"), 0o755)
	}
	return marker
}

// Git pushes to every URL of the upstream. A partial failure must still
// say which copy has the final commit, without publishing the URLs.
func TestGitLandVerifiesIndividualPushDestinations(t *testing.T) {
	r := newLandRig(t)
	mirror := filepath.Join(t.TempDir(), "mirror.git")
	r.git(r.repo, "init", "--bare", "-b", "main", mirror)
	for _, dst := range []string{r.remote, mirror} {
		r.git(r.repo, "remote", "set-url", "--add", "--push", "origin", dst)
	}
	r.write(r.tree, "first", "one")
	got, err := r.land("first")
	if err != nil || !strings.Contains(got, "primary verified") || !strings.Contains(got, "mirror 1 verified") || !strings.Contains(got, r.git(r.repo, "rev-parse", "main")) {
		t.Fatalf("receipt: %q %v", got, err)
	}
	r.git(mirror, "config", "receive.hideRefs", "refs/heads/main")
	r.write(r.tree, "second", "two")
	_, err = r.land("second")
	if err == nil || !strings.Contains(err.Error(), "primary verified") || !strings.Contains(err.Error(), "mirror 1 missing commit") {
		t.Fatalf("partial push: %v", err)
	}
}

func TestTaskChangesIsolatesEditsToTheSamePath(t *testing.T) {
	r := newLandRig(t)
	commit := func(file, text string) string {
		t.Helper()
		r.write(r.tree, file, text)
		r.git(r.tree, "add", file)
		r.git(r.tree, "commit", "-qm", file)
		return r.git(r.tree, "rev-parse", "HEAD")
	}
	first := commit("app.txt", "mine\n")
	upstream := commit("app.txt", "mine\nother contributor\n")
	second := commit("second.txt", "also mine\n")
	history := []log.Landing{{Base: r.base, Head: first}, {Base: upstream, Head: second}}
	check := func(head string, pending bool, extra string) {
		t.Helper()
		got, n, err := TaskChanges(t.Context(), DefaultOptions(r.tree), head, history, 4096, 65536)
		if err != nil || n != 0 || len(got) != 2 || got[0].Path != "app.txt" || got[0].Uncommitted != pending || !strings.Contains(got[0].Diff, "+mine") || strings.Contains(got[0].Diff, "other contributor") || !strings.Contains(got[0].Diff, extra) {
			t.Fatalf("task patches: %+v, omitted %d, err %v", got, n, err)
		}
	}
	check(second, false, "")
	const final = "mine\nother contributor\nlast edit\n"
	r.write(r.tree, "app.txt", final)
	check(second, true, "+last edit")
	third := commit("app.txt", final)
	history = append(history, log.Landing{Base: second, Head: third})
	check(third, false, "+last edit")
}

func TestTaskChangesDropsUnstagedUndo(t *testing.T) {
	for _, action := range []string{"edit", "delete"} {
		t.Run(action, func(t *testing.T) {
			r := newLandRig(t)
			if action == "delete" {
				r.git(r.tree, "rm", "-q", "app.txt")
			} else {
				r.write(r.tree, "app.txt", "temporary\n")
				r.git(r.tree, "add", "app.txt")
			}
			r.git(r.tree, "commit", "-qm", action)
			head := r.git(r.tree, "rev-parse", "HEAD")
			history := []log.Landing{{Base: r.base, Head: head}}
			check := func(want int) {
				t.Helper()
				for _, size := range []int{0, 4096} {
					got, n, err := TaskChanges(t.Context(), DefaultOptions(r.tree), head, history, size, 65536)
					if err != nil || n != 0 || len(got) != want || (want == 1 && !got[0].Uncommitted) {
						t.Fatalf("limit %d: %+v, omitted %d, error %v", size, got, n, err)
					}
				}
			}
			r.write(r.tree, "app.txt", "one\ntwo\nthree\n")
			check(0)
			r.git(r.tree, "add", "app.txt")
			check(0)
			r.git(r.tree, "update-index", "--chmod=+x", "app.txt")
			if err := os.Chmod(filepath.Join(r.tree, "app.txt"), 0755); err != nil {
				t.Fatal(err)
			}
			check(1)
		})
	}
}
