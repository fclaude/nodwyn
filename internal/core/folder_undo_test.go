package core

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/prim"
	"github.com/fclaude/nodwyn/internal/sandbox"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// folderRig is a session with a work box in repo and data of its own, as the
// daemon's tasks have.
func folderRig(t *testing.T, repo string, turns ...fake.Turn) *rig {
	t.Helper()
	t.Setenv(config.BoxEnv, config.BoxOn)
	srv := fake.NewT(t, turns...)
	t.Cleanup(srv.Close)
	cfg := config.Default()
	cfg.Control.URL, cfg.Control.Model = srv.URL, "test-model"
	logb := &logbuf.Buffer{}
	root := t.TempDir()
	s, err := New(Options{Config: cfg, Repo: repo, Version: "test", Provider: llm.NewOllama(srv.URL), LogWriter: logb,
		Paths: config.PathsUnder(filepath.Join(root, "config"), filepath.Join(root, "data"))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.Box(); err != nil {
		if errors.Is(err, sandbox.ErrUnavailable) {
			t.Skipf("no work box here: %v", err)
		}
		t.Fatal(err)
	}
	return &rig{t: t, s: s, srv: srv, repo: repo, logb: logb}
}

func sh(id, line string) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", line}}}}}
}

func (r *rig) snapshots() (turns []uint64) {
	for _, ev := range r.logged() {
		var snap log.TurnSnapshot
		if ev.Kind == log.KindTurnSnapshot && ev.Decode(&snap) == nil {
			turns = append(turns, snap.Turn)
		}
	}
	return turns
}

// undo undoes or redoes a turn and waits for idle: the result is told while
// the session is still busy, when a second undo is refused.
func (r *rig) undo(turn uint64, redo bool) {
	r.t.Helper()
	id, err := r.s.UndoTurn(turn, redo, "test")
	if err != nil {
		r.t.Fatal(err)
	}
	told := false
	for _, ev := range r.drain("n") {
		if p, ok := ev.Payload.(event.Policy); ok && ev.Kind == event.PolicyResult && p.ID == id {
			if p.Err != "" {
				r.t.Fatalf("undo: %s", p.Err)
			}
			told = true
		}
	}
	if !told {
		r.t.Fatal("the undo ended without a result")
	}
}

func changedPaths(changes []prim.Change) (out []string) {
	for _, c := range changes {
		out = append(out, c.Status+" "+c.Path)
	}
	slices.Sort(out)
	return out
}

// changes is what the listing and the totals say the task changed, from its
// log as it is now: "?" when no turn.changes was recorded.
func (r *rig) changes() string {
	r.t.Helper()
	var fold infoFold
	var totals totalsFold
	for _, ev := range r.logged() {
		if err := fold.observe(r.s.ID(), ev); err != nil {
			r.t.Fatal(err)
		}
		totals.observe(ev)
	}
	if fold.Info.Changed == nil || totals.Files == nil {
		return "?"
	}
	var out []string
	for _, f := range totals.Files.Files {
		out = append(out, f.Status+" "+f.Path)
	}
	for _, path := range totals.Files.Outside {
		out = append(out, "outside "+path)
	}
	if *fold.Info.Changed != len(out)+totals.Files.Omitted || len(fold.Info.Changes) != len(out) {
		r.t.Fatalf("the listing says %d files, %q, and the totals %q", *fold.Info.Changed, fold.Info.Changes, out)
	}
	return strings.Join(out, ", ")
}

// What a command changed is in the task's list of changed files, as what a
// file tool wrote is, and leaves it when the turn is undone; a file git
// ignores, which no comparison shows, stays named. A list made of the file
// tools' writes alone said "No files changed" of a task that only ran
// commands.
func TestATaskListsWhatItsCommandsChanged(t *testing.T) {
	for _, kind := range []string{"folder", "git"} {
		t.Run(kind, func(t *testing.T) {
			repo := t.TempDir()
			must.WriteFile(t, filepath.Join(repo, "old.txt"), []byte("keep me\n"), 0o644)
			must.WriteFile(t, filepath.Join(repo, ".gitignore"), []byte("*.log\n"), 0o644)
			if kind == "git" {
				for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-qm", "start"}} {
					git := exec.Command("git", args...)
					git.Dir = repo
					if out, err := git.CombinedOutput(); err != nil {
						t.Fatalf("git %v: %v %s", args, err, out)
					}
				}
			}
			write := func(id, path string) fake.Turn {
				return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "fs-write", Args: map[string]any{"path": path, "content": "x\n"}}}}
			}
			r := folderRig(t, repo, fake.Turn{Content: "nothing to do"},
				sh("a", "rm old.txt; echo new > made.txt"), write("b", "tool.txt"), write("c", "run.log"), fake.Turn{Content: "done"},
				fake.Turn{Content: "all well"})
			say := func(text string) {
				r.s.Send(text)
				if asked := r.drainAsked("n"); len(asked) > 0 {
					t.Fatalf("asked %v", asked)
				}
			}
			say("look")
			if got := r.changes(); got != "" {
				t.Fatalf("a turn that changed nothing lists %q", got)
			}
			say("work")
			want, after := "A made.txt, D old.txt, A tool.txt, outside run.log", "outside run.log"
			if kind == "folder" {
				// The store keeps every file, so nothing is outside it.
				want, after = "A made.txt, D old.txt, A run.log, A tool.txt", ""
			}
			if got := r.changes(); got != want {
				t.Fatalf("the task lists %q, want %q", got, want)
			}
			records := strings.Count(r.logb.String(), `"turn.changes"`)
			say("and?")
			if got := strings.Count(r.logb.String(), `"turn.changes"`); got != records {
				t.Fatalf("a turn that changed nothing more recorded the list again: %d records, then %d", records, got)
			}
			turns := r.snapshots()
			r.undo(turns[1], false)
			if got := r.changes(); got != after {
				t.Fatalf("after the undo the task lists %q, want %q", got, after)
			}
		})
	}
}

// In a folder of documents, with no git, a turn is undone, the undo is
// undone, and what the task changed is listed with its lines (ADR 65,
// amended 2026-12-21).
func TestAFolderWithoutGitHasUndoAndReview(t *testing.T) {
	repo := t.TempDir()
	must.WriteFile(t, filepath.Join(repo, "letter.txt"), []byte("Dear Ada\nThank you\n"), 0o600)
	must.WriteFile(t, filepath.Join(repo, "old.txt"), []byte("keep me\n"), 0o644)
	must.WriteFile(t, filepath.Join(repo, ".env"), []byte("KEY=abc\n"), 0o600)
	r := folderRig(t, repo,
		sh("a", "rm old.txt; printf 'Dear Grace\\nThank you\\n' > letter.txt; mkdir -p out && echo new > out/new.txt"), fake.Turn{Content: "done"},
		sh("b", "echo second > second.txt"), fake.Turn{Content: "done"})
	if _, _, _, err := r.s.Changed(t.Context(), 1<<20, 1<<20); !errors.Is(err, ErrNoTurnKept) {
		t.Fatalf("before any turn: %v", err)
	}
	for _, text := range []string{"tidy up", "and more"} {
		r.s.Send(text)
		if asked := r.drainAsked("n"); len(asked) > 0 {
			t.Fatalf("asked %v", asked)
		}
	}
	turns := r.snapshots()
	if len(turns) != 2 {
		t.Fatalf("%d turns are kept, want 2:\n%s", len(turns), r.logb.String())
	}
	changes, omitted, since, err := r.s.Changed(t.Context(), 1<<20, 1<<20)
	if err != nil || omitted != 0 || since.IsZero() {
		t.Fatal(err, omitted, since)
	}
	if got, want := changedPaths(changes), []string{"A out/new.txt", "A second.txt", "D old.txt", "M letter.txt"}; !slices.Equal(got, want) {
		t.Fatalf("the task changed %q, want %q", got, want)
	}
	for _, c := range changes {
		if c.Path == "letter.txt" && (!strings.Contains(c.Diff, "-Dear Ada") || !strings.Contains(c.Diff, "+Dear Grace")) {
			t.Errorf("letter.txt's lines:\n%s", c.Diff)
		}
	}
	text := func(name string) string { b, _ := os.ReadFile(filepath.Join(repo, name)); return string(b) }
	r.undo(turns[0], false)
	if text("letter.txt") != "Dear Ada\nThank you\n" || text("old.txt") != "keep me\n" || text("second.txt") != "" || text("out/new.txt") != "" || text(".env") != "KEY=abc\n" {
		t.Errorf("after the undo: %q %q %q %q %q", text("letter.txt"), text("old.txt"), text("second.txt"), text("out/new.txt"), text(".env"))
	}
	r.undo(turns[0], true)
	if text("letter.txt") != "Dear Grace\nThank you\n" || text("old.txt") != "" || text("second.txt") != "second\n" {
		t.Errorf("after putting the changes back: %q %q %q", text("letter.txt"), text("old.txt"), text("second.txt"))
	}
	if _, err := r.s.UndoTurn(turns[1], true, "test"); err == nil || !strings.Contains(err.Error(), "was not undone") {
		t.Errorf("putting back a turn that was not undone: %v", err)
	}
	// Nothing of it is in the folder, and it goes with the task.
	if entries, _ := os.ReadDir(repo); len(entries) != 4 {
		t.Errorf("the folder holds %v", entries)
	}
}

// Where no git says what changed, a file a command wrote or moved is a change
// like one a file tool made: the turn is not told that nothing changed, and
// one that only looked is.
func TestACommandsChangeInAFolderIsAChange(t *testing.T) {
	const nothing = "No file has changed."
	for line, told := range map[string]bool{"echo 42 > answer.txt": false, "mv a.txt b.txt": false, "cat a.txt": true} {
		repo := t.TempDir()
		must.WriteFile(t, filepath.Join(repo, "a.txt"), []byte("a\n"), 0o644)
		r := folderRig(t, repo, sh("c", line), fake.Turn{Content: "done"}, fake.Turn{Content: "done"})
		r.s.opts.Unattended = true
		if e := r.turn("do it"); e != "" {
			t.Fatal(e)
		}
		if got := requestsMention(r, nothing) > 0; got != told {
			t.Errorf("%s: told that nothing changed %v, want %v", line, got, told)
		}
	}
}

// A task in the repository itself, not in a worktree, has the same: files git
// does not track are compared as they were, not called added.
func TestATaskInARepositoryListsWhatItChanged(t *testing.T) {
	repo := t.TempDir()
	must.WriteFile(t, filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644)
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "commit", "-qm", "start"}} {
		git := exec.Command("git", args...)
		git.Dir = repo
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	must.WriteFile(t, filepath.Join(repo, "draft.txt"), []byte("one\n"), 0o644)
	must.WriteFile(t, filepath.Join(repo, "same.txt"), []byte("same\n"), 0o644)
	r := folderRig(t, repo, sh("a", "echo two > draft.txt; echo x > made.txt"), fake.Turn{Content: "done"})
	r.s.Send("edit")
	r.drainAsked("n")
	changes, _, since, err := r.s.Changed(t.Context(), 1<<20, 1<<20)
	if got, want := changedPaths(changes), []string{"A made.txt", "M draft.txt"}; err != nil || since.IsZero() || !slices.Equal(got, want) {
		t.Fatalf("changed %q since %v (%v), want %q", got, since, err, want)
	}
	turn := r.snapshots()[0]
	r.undo(turn, false)
	r.undo(turn, true)
	if b, _ := os.ReadFile(filepath.Join(repo, "draft.txt")); string(b) != "two\n" {
		t.Errorf("after putting the changes back, draft.txt is %q", b)
	}
}
