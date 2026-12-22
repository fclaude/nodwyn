package turnkeep

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/test/fakes/must"
)

type world struct {
	t        *testing.T
	root     string
	projects string
	store    Store
	folder   Folder
}

func newWorld(t *testing.T) *world {
	w := &world{t: t, root: t.TempDir(), projects: t.TempDir()}
	w.store = Store{Dir: filepath.Join(w.projects, "p1", "turns")}
	w.folder = Folder{Root: w.root, Deny: func(rel string) bool { return filepath.Base(rel) == ".env" }}
	return w
}

func (w *world) at(rel string) string { return filepath.Join(w.root, filepath.FromSlash(rel)) }

func (w *world) write(rel, text string, mode fs.FileMode) {
	w.t.Helper()
	must.MkdirAll(w.t, filepath.Dir(w.at(rel)), 0o755)
	must.WriteFile(w.t, w.at(rel), []byte(text), mode)
	if err := os.Chmod(w.at(rel), mode); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) text(rel string) string {
	b, err := os.ReadFile(w.at(rel))
	if err != nil {
		return "(" + rel + " is not there)"
	}
	return string(b)
}

func (w *world) take(name string) {
	w.t.Helper()
	if err := w.store.Take(w.t.Context(), w.folder, "task", name); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) restore(name, undone string) (changed, left []string) {
	w.t.Helper()
	changed, left, err := w.store.Restore(w.t.Context(), w.folder, "task", name, undone)
	if err != nil {
		w.t.Fatal(err)
	}
	return changed, left
}

func (w *world) objects() int {
	files, _ := filepath.Glob(filepath.Join(w.store.Dir, "objects", "*", "*"))
	return len(files)
}

// What a turn changed, deleted, renamed and added goes back, with the modes
// and times the files had; the undo can be undone.
func TestAFolderIsPutBackAsItWas(t *testing.T) {
	w := newWorld(t)
	w.write("letter.txt", "Dear Ada\n", 0o600)
	w.write("2026/may.csv", "a,b\n1,2\n", 0o644)
	w.write("run.sh", "#!/bin/sh\n", 0o755)
	must.MkdirAll(t, w.at("empty/inner"), 0o755)
	if err := os.Symlink("letter.txt", w.at("latest")); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(w.at("letter.txt"), old, old); err != nil {
		t.Fatal(err)
	}
	w.take("1")

	w.write("letter.txt", "gone\n", 0o644)
	w.write("new/deep/draft.txt", "added\n", 0o644)
	for _, err := range []error{os.RemoveAll(w.at("2026")), os.RemoveAll(w.at("empty")), os.Remove(w.at("latest")), os.Rename(w.at("run.sh"), w.at("go.sh"))} {
		if err != nil {
			t.Fatal(err)
		}
	}
	w.write("2026", "a file where a folder was", 0o644)

	changed, left := w.restore("1", "1-undone")
	if w.text("letter.txt") != "Dear Ada\n" || w.text("2026/may.csv") != "a,b\n1,2\n" || w.text("run.sh") != "#!/bin/sh\n" {
		t.Errorf("the files: %q %q %q", w.text("letter.txt"), w.text("2026/may.csv"), w.text("run.sh"))
	}
	info, err := os.Stat(w.at("letter.txt"))
	if err != nil || info.Mode().Perm() != 0o600 || !info.ModTime().Equal(old) {
		t.Errorf("letter.txt: %v %v %v, want 0600 and %v", info.Mode(), info.ModTime(), err, old)
	}
	if info, err := os.Stat(w.at("run.sh")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("run.sh lost its mode: %v", err)
	}
	if to, _ := os.Readlink(w.at("latest")); to != "letter.txt" {
		t.Errorf("the link leads to %q", to)
	}
	if info, err := os.Stat(w.at("empty/inner")); err != nil || !info.IsDir() {
		t.Errorf("the empty folder: %v", err)
	}
	for _, gone := range []string{"new", "go.sh"} {
		if _, err := os.Lstat(w.at(gone)); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s, which the turn added, is still there (%v)", gone, err)
		}
	}
	if len(left) != 0 || !slices.Contains(changed, "letter.txt") || !slices.Contains(changed, "new/deep/draft.txt") {
		t.Errorf("changed %q, left %q", changed, left)
	}
	w.restore("1-undone", "1-redone")
	if w.text("letter.txt") != "gone\n" || w.text("new/deep/draft.txt") != "added\n" || w.text("2026") != "a file where a folder was" {
		t.Errorf("undoing the undo: %q %q %q", w.text("letter.txt"), w.text("new/deep/draft.txt"), w.text("2026"))
	}
}

// What was there and was not kept is never removed or rewritten, whatever
// the turn did that would let it be kept now: a credential file, a file that
// was too large and has shrunk, a folder that was a repository.
func TestWhatWasNotKeptIsLeftAlone(t *testing.T) {
	defer func(n int64) { maxFile = n }(maxFile)
	maxFile = 10
	w := newWorld(t)
	w.write(".env", "KEY=before", 0o600)
	w.write("film.mov", "more than ten bytes", 0o644)
	w.write("site/.git/HEAD", "ref", 0o644)
	w.write("site/index.txt", "mine", 0o644)
	w.write("note.txt", "a", 0o644)
	w.take("1")
	if raw, _ := os.ReadFile(filepath.Join(w.store.Dir, "tasks", "task", "1.json")); !strings.Contains(string(raw), ".env") || w.objects() != 1 {
		t.Fatalf("kept %d contents, want note.txt's alone; the manifest: %s", w.objects(), raw)
	}
	w.write(".env", "KEY=after", 0o600)
	w.write("film.mov", "short", 0o644)
	if err := os.RemoveAll(w.at("site/.git")); err != nil {
		t.Fatal(err)
	}
	w.write("note.txt", "b", 0o644)
	w.write("node_modules/x.js", "made by the turn", 0o644)
	changed, left := w.restore("1", "1-undone")
	if w.text(".env") != "KEY=after" || w.text("film.mov") != "short" || w.text("site/index.txt") != "mine" {
		t.Errorf("not left alone: %q %q %q", w.text(".env"), w.text("film.mov"), w.text("site/index.txt"))
	}
	if !slices.Equal(changed, []string{"note.txt"}) || !slices.Equal(left, []string{"film.mov", "node_modules/", "site/index.txt"}) {
		t.Errorf("changed %q, left %q", changed, left)
	}
}

// The copies nodwyn itself keeps in the folder, of a file before each write
// and of what was attached, are not the turn's work: a look does not name
// them, and an undo does not take the history of a file with it. What a person
// keeps beside them is theirs.
func TestNodwynsOwnCopiesAreNotTheFolders(t *testing.T) {
	w := newWorld(t)
	w.write("note.txt", "a", 0o644)
	w.write(".nodwyn/init.scm", "; mine", 0o644)
	w.take("1")
	w.write("note.txt", "b", 0o644)
	w.write(".nodwyn/init.scm", "; changed", 0o644)
	w.write(".nodwyn/versions/index.jsonl", "a line", 0o600)
	w.write(".nodwyn/attachments/x/scan.pdf", "%PDF", 0o600)
	changes, err := w.store.Changes(w.t.Context(), w.folder, "task", "1")
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, c := range changes {
		named = append(named, c.Path)
	}
	if !slices.Equal(named, []string{".nodwyn/init.scm", "note.txt"}) {
		t.Errorf("a look names %q, want the person's two files", named)
	}
	changed, left := w.restore("1", "1-undone")
	if w.text("note.txt") != "a" || w.text(".nodwyn/init.scm") != "; mine" {
		t.Errorf("not put back: %q %q", w.text("note.txt"), w.text(".nodwyn/init.scm"))
	}
	if w.text(".nodwyn/versions/index.jsonl") != "a line" || w.text(".nodwyn/attachments/x/scan.pdf") != "%PDF" {
		t.Error("the undo took nodwyn's own copies")
	}
	if len(changed) != 2 || len(left) != 0 {
		t.Errorf("changed %q, left %q", changed, left)
	}
}

// A file is read again only when it may have changed, and a change that
// keeps the size and sets the time back is still seen.
func TestAChangeThatHidesIsSeen(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one", 0o644)
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(w.at("a.txt"), past, past); err != nil {
		t.Fatal(err)
	}
	w.take("1")
	w.write("a.txt", "two", 0o644)
	if err := os.Chtimes(w.at("a.txt"), past, past); err != nil {
		t.Fatal(err)
	}
	w.take("2")
	w.write("a.txt", "six", 0o644)
	w.restore("2", "2-undone")
	if w.text("a.txt") != "two" {
		t.Errorf("the second turn kept %q", w.text("a.txt"))
	}
	w.restore("1", "1-undone")
	if w.text("a.txt") != "one" {
		t.Errorf("the first turn kept %q", w.text("a.txt"))
	}
}

// A link the turn plants leads nothing out of the folder: neither a file it
// points at into the store, nor a file put back through it.
func TestALinkLeadsNothingOutOfTheFolder(t *testing.T) {
	w := newWorld(t)
	outside := t.TempDir()
	must.WriteFile(t, filepath.Join(outside, "secret.txt"), []byte("not the folder's"), 0o600)
	w.write("docs/a.txt", "a", 0o644)
	w.take("1")
	if err := os.RemoveAll(w.at("docs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, w.at("docs")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), w.at("s.txt")); err != nil {
		t.Fatal(err)
	}
	w.restore("1", "1-undone")
	if w.text("docs/a.txt") != "a" {
		t.Errorf("docs/a.txt is %q", w.text("docs/a.txt"))
	}
	entries, _ := os.ReadDir(outside)
	if len(entries) != 1 {
		t.Errorf("the undo wrote outside the folder: %v", entries)
	}
	if b, _ := os.ReadFile(filepath.Join(outside, "secret.txt")); string(b) != "not the folder's" {
		t.Errorf("the undo changed a file outside: %q", b)
	}
	objects, _ := filepath.Glob(filepath.Join(w.store.Dir, "objects", "*", "*"))
	for _, o := range objects {
		if b, _ := os.ReadFile(o); strings.Contains(string(b), "not the folder's") {
			t.Error("a file outside the folder was kept")
		}
	}
}

func TestAFolderPastTheLimitsIsNotKept(t *testing.T) {
	defer func(a int64, b int) { maxTotal, maxFiles = a, b }(maxTotal, maxFiles)
	w := newWorld(t)
	w.write("a", "12345", 0o644)
	w.write("b", "12345", 0o644)
	maxTotal = 8
	if err := w.store.Take(t.Context(), w.folder, "task", "1"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("past the size: %v", err)
	}
	maxTotal, maxFiles = 100, 1
	if err := w.store.Take(t.Context(), w.folder, "task", "1"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("past the count: %v", err)
	}
	if w.store.Has("task", "1") {
		t.Error("half a folder was kept")
	}
	if _, _, err := w.store.Restore(t.Context(), w.folder, "task", "1", "u"); !errors.Is(err, ErrNotKept) {
		t.Errorf("restoring a turn that is not kept: %v", err)
	}
	for _, bad := range []string{"", "..", "a/b", ".x"} {
		if err := w.store.Take(t.Context(), w.folder, bad, "1"); err == nil {
			t.Errorf("a task called %q was taken", bad)
		}
	}
}

// Turns go after two weeks and with their task, and the contents only they
// held with them: the store is a copy of a person's files.
func TestTurnsAndTheirContentsAreForgotten(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "old and deleted since", 0o644)
	w.take("1")
	w.write("a.txt", "new", 0o644)
	w.take("2")
	if w.objects() != 2 {
		t.Fatalf("%d contents, want 2", w.objects())
	}
	was := time.Now().Add(-Kept - time.Hour)
	if err := os.Chtimes(filepath.Join(w.store.Dir, "tasks", "task", "1.json"), was, was); err != nil {
		t.Fatal(err)
	}
	if err := Prune(w.projects, time.Now()); err != nil {
		t.Fatal(err)
	}
	if w.store.Has("task", "1") || !w.store.Has("task", "2") || w.objects() != 1 {
		t.Errorf("after pruning: turn 1 %v, turn 2 %v, %d contents", w.store.Has("task", "1"), w.store.Has("task", "2"), w.objects())
	}
	if err := DeleteTask(w.projects, "task"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(w.store.Dir, "latest.json")); w.objects() != 0 || !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after the task was deleted: %d contents, the list of files %v", w.objects(), err)
	}
}

func TestChangesSinceATurn(t *testing.T) {
	w := newWorld(t)
	w.write("same.txt", "s", 0o644)
	w.write("edited.txt", "before", 0o644)
	w.write("removed.txt", "r", 0o644)
	w.write(".env", "KEY=1", 0o600)
	w.take("1")
	w.write("edited.txt", "after", 0o644)
	w.write("added/x.txt", "x", 0o644)
	w.write(".env", "KEY=2", 0o600)
	if err := os.Remove(w.at("removed.txt")); err != nil {
		t.Fatal(err)
	}
	got, err := w.store.Changes(t.Context(), w.folder, "task", "1")
	if want := []Change{{"added/x.txt", "A"}, {"edited.txt", "M"}, {"removed.txt", "D"}}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("changes %v (%v), want %v", got, err, want)
	}
	if b, ok := w.store.Content("task", "1", "edited.txt", 100); !ok || string(b) != "before" {
		t.Errorf("the file as it was: %q %v", b, ok)
	}
	if _, ok := w.store.Content("task", "1", "edited.txt", 3); ok {
		t.Error("a file past the limit was read")
	}
	if n := w.objects(); n != 3 {
		t.Errorf("listing the changes kept contents: %d, want 3", n)
	}
}
