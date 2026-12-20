package guard

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

var writePrim = &scheme.Prim{Name: "fs-edit", Meta: scheme.Meta{Doc: "d", Irreversible: true, Params: []scheme.Param{
	{Name: "path", Type: "string", Role: "path"}, {Name: "old", Type: "string"}, {Name: "new", Type: "string", Role: "payload"},
}}}

func writeArgs(path string) []scheme.Value {
	return []scheme.Value{scheme.Str(path), scheme.Str("a"), scheme.Str("b")}
}

func TestProtectedPathsMatch(t *testing.T) {
	for rel, want := range map[string]bool{
		"internal/scheme/x.go":  false,
		".nodwyn/allow.toml":    true,
		"scripts/promote.sh":    true,
		"Makefile":              true,
		".GIT/hooks/pre-commit": true,
		"internal/../.nodwyn/x": true,
	} {
		if got := IsProtected(rel); got != want {
			t.Errorf("IsProtected(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestConfirmedWriteLogsDetail(t *testing.T) {
	for _, allowed := range []bool{true, false} {
		lg := &decisionLog{}
		g := New(ConfirmFunc(func(context.Context, Prompt) (bool, error) { return allowed, nil }), lg,
			fixed{"preview", Decision{Verdict: Confirm, Detail: "--- a.txt\n+++ a.txt\n@@ -1 +1 @@\n-before\n+after\n"}})
		err := g.Before(context.Background(), writePrim, writeArgs("a.txt"))
		if allowed && err != nil {
			t.Fatal(err)
		}
		if !allowed && err == nil {
			t.Fatal("denied request was allowed")
		}
		if len(lg.decisions) != 1 {
			t.Fatalf("decisions: %+v", lg.decisions)
		}
		rec := lg.decisions[0]
		if allowed && (rec.Answer != "yes" || !strings.Contains(rec.Detail, "+after")) {
			t.Fatalf("approved preview lost: %+v", rec)
		}
		if !allowed && rec.Answer != "no" {
			t.Fatalf("denial lost: %+v", rec)
		}
	}
}

// A write to a protected path is a security confirm however the path is
// spelled: relative, absolute, through "..", in another case (macOS file
// systems ignore it), or through a symbolic link.
func TestProtectedPathsAreSecurityConfirms(t *testing.T) {
	root := t.TempDir()
	must.MkdirAll(t, filepath.Join(root, ".git", "hooks"), 0o755)
	must.MkdirAll(t, filepath.Join(root, "src"), 0o755)
	if err := os.Symlink(filepath.Join(root, ".git"), filepath.Join(root, "src", "meta")); err != nil {
		t.Fatal(err)
	}
	pp := ProtectedPaths{Root: root}
	for _, path := range []string{
		".nodwyn/init.scm",
		"./.nodwyn/init.scm",
		filepath.Join(root, ".git", "hooks", "pre-commit"),
		"src/../.git/hooks/pre-commit",
		".GIT/hooks/pre-commit",
		"src/meta/hooks/pre-commit",
		"Makefile",
		"scripts/release.sh",
	} {
		d := pp.Check(context.Background(), writePrim, writeArgs(path))
		if d.Verdict != Confirm || !d.Security {
			t.Errorf("%s: %+v", path, d)
		}
	}
	for _, path := range []string{"src/main.go", "docs/scripts.md", "Makefile.bak"} {
		if d := pp.Check(context.Background(), writePrim, writeArgs(path)); d.Verdict != Allow {
			t.Errorf("%s should be an ordinary write: %+v", path, d)
		}
	}
	// A standing approval never waives it.
	g := New(AutoAllow, nil, pp, FolderWrites{})
	if err := g.Before(context.Background(), writePrim, writeArgs("src/meta/hooks/pre-commit")); err == nil ||
		!strings.Contains(err.Error(), "unattended runs (--yolo) never approve it") {
		t.Fatalf("unattended protected write: %v", err)
	}
}

// In a session whose commands run in a work box the workspace is the
// task's: its Makefile, scripts/, CI definitions and .nodwyn/'s files are
// ordinary writes, as a command in the box writes them, while git's
// directory and nodwyn's own state, which the box refuses a command too,
// still need a person (ADR 65, amended 2026-12-17 and 2026-12-18).
func TestABoxedSessionsScriptsAreOrdinaryWrites(t *testing.T) {
	root := t.TempDir()
	must.MkdirAll(t, filepath.Join(root, ".git", "hooks"), 0o755)
	must.MkdirAll(t, filepath.Join(root, "src"), 0o755)
	must.Symlink(t, filepath.Join(root, ".git"), filepath.Join(root, "src", "meta"))
	pp := ProtectedPaths{Root: root, Box: true}
	for _, path := range []string{"Makefile", "scripts/release.sh", ".github/workflows/ci.yml", ".gitea/workflows/ci.yml", "src/main.go", ".nodwyn/scratch/measure-phone.js", ".nodwyn/init.scm", ".NODWYN/notes.md"} {
		if d := pp.Check(context.Background(), writePrim, writeArgs(path)); d.Verdict != Allow {
			t.Errorf("%s should be an ordinary write in a boxed session: %+v", path, d)
		}
	}
	for _, path := range []string{
		".git/hooks/pre-commit",
		".GIT/config",
		"src/meta/hooks/pre-commit",
		".nodwyn/worktrees/other/main.go",
		".Nodwyn/Versions/index.jsonl",
	} {
		if d := pp.Check(context.Background(), writePrim, writeArgs(path)); d.Verdict != Confirm || !d.Security {
			t.Errorf("%s: %+v", path, d)
		}
	}
}
