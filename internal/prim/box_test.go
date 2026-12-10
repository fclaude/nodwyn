package prim

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"
)

// hostPrograms are the programs the host starts itself, outside the work
// box (ADR 65), by file: each with a fixed program and arguments nodwyn
// chose, never the model's. Every other program the primitives or the core
// start goes through command, and so through the box. A new exec.Command
// in these packages fails TestProgramsStartInTheBox until it is listed
// here, with its reason, or made through command.
var hostPrograms = map[string]struct {
	n   int
	why string
}{
	"internal/prim/shell.go":    {2, "command itself, which runs a program as nodwyn's child only when the box is off"},
	"internal/prim/git.go":      {1, "git, the host's own, on the repository (diff, status, land)"},
	"internal/prim/planspec.go": {2, "git archive and tar, making test-before's copy of HEAD"},
	"internal/prim/docs.go":     {1, "pandoc, converting a document doc-export was given"},
	"internal/prim/outline.go":  {2, "python3 -I and ctags, reading a file for its outline with nodwyn's own script"},
	"internal/prim/term.go":     {1, "tmux kill-server on the box's own socket, when the session closes"},
	"internal/core/worktree.go": {1, "git, making and removing the session's worktree"},
}

var startsProgram = regexp.MustCompile(`exec\.Command(Context)?\(`)

func TestProgramsStartInTheBox(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string]int{}
	for _, dir := range []string{"internal/prim", "internal/core"} {
		files, err := filepath.Glob(filepath.Join(root, dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(startsProgram.FindAll(raw, -1)); n > 0 {
				found[filepath.ToSlash(filepath.Join(dir, filepath.Base(f)))] = n
			}
		}
	}
	for file, n := range found {
		want, ok := hostPrograms[file]
		if !ok || want.n != n {
			t.Errorf("%s starts %d programs with exec.Command; a program the model's work runs goes through command (the work box, ADR 65), and one the host runs itself is listed in hostPrograms with its reason", file, n)
		}
	}
	for file := range hostPrograms {
		if found[file] == 0 {
			t.Errorf("hostPrograms lists %s, which starts no program any more", file)
		}
	}
}

// With the box on and none to be had, every command refuses, saying why:
// no box, no commands (ADR 65).
func TestCommandsRefuseWithoutTheBox(t *testing.T) {
	o := DefaultOptions(t.TempDir())
	o.NoBox = errors.New("bubblewrap is not installed")
	_, err := command(o, nil, "true", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "work box") || !strings.Contains(err.Error(), "bubblewrap is not installed") {
		t.Fatalf("a command without its box: %v", err)
	}
	in := scheme.New()
	if err := Register(in, o); err != nil {
		t.Fatal(err)
	}
	_, err = in.EvalString(context.Background(), `(shell-exec "true" '())`)
	if err == nil || !strings.Contains(err.Error(), "bubblewrap is not installed") {
		t.Fatalf("shell-exec without its box: %v", err)
	}
}
