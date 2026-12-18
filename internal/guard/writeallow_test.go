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

func TestWriteAllowPrefixesAndProtected(t *testing.T) {
	w := NewWriteAllow("internal/", "docs/scheme.md", ".nodwyn/", "")
	if got := strings.Join(w.List(), ","); got != ".nodwyn/,docs/scheme.md,internal/" {
		t.Fatalf("list: %s", got)
	}
	for rel, want := range map[string]string{
		"internal/scheme/x.go":  "internal/",
		"internal":              "",
		"docs/scheme.md":        "docs/scheme.md",
		"docs/other.md":         "",
		".nodwyn/allow.toml":    "", // protected even though listed
		"scripts/promote.sh":    "",
		"Makefile":              "",
		"internal/../.nodwyn/x": "",
	} {
		if got := w.Match(rel); got != want {
			t.Errorf("Match(%q) = %q, want %q", rel, got, want)
		}
	}
	for rel, want := range map[string]string{"internal/scheme/x.go": "internal/scheme/", "README.md": "README.md"} {
		if got := DirPrefix(rel); got != want {
			t.Errorf("DirPrefix(%q) = %q, want %q", rel, got, want)
		}
	}
}

func TestStandingWriteOutranksConfirmAndLogsDetail(t *testing.T) {
	asked := 0
	g := New(ConfirmFunc(func(context.Context, Prompt) (bool, error) { asked++; return false, nil }), nil,
		MetaPolicy{}, fixed{"preview", Decision{Verdict: Confirm, Reason: "changes x", Detail: "--- diff ---"}}, NewWriteAllow("internal/"))
	if err := g.Before(context.Background(), writePrim, writeArgs("internal/a.go")); err != nil || asked != 0 {
		t.Fatalf("standing write: %v asked=%d", err, asked)
	}
	if err := g.Before(context.Background(), writePrim, writeArgs("cmd/main.go")); err == nil || asked != 1 {
		t.Fatalf("unapproved write should prompt: %v asked=%d", err, asked)
	}
	if err := g.Before(context.Background(), writePrim, writeArgs(".nodwyn/allow.toml")); err == nil || asked != 2 {
		t.Fatalf("protected path must prompt even if listed: %v asked=%d", err, asked)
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
	os.MkdirAll(filepath.Join(root, ".git", "hooks"), 0o755)
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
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
	g := New(AutoAllow, nil, pp, NewWriteAllow("src/"))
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

// A standing write approval matched a path as written, so an approval of
// docs/ covered docs/link/x.go when docs/link led to internal/. A write is
// covered only when where it lands is under an approved prefix too.
func TestAStandingWriteApprovalFollowsLinks(t *testing.T) {
	root := t.TempDir()
	must.MkdirAll(t, filepath.Join(root, "docs"), 0o755)
	must.MkdirAll(t, filepath.Join(root, "internal"), 0o755)
	must.Symlink(t, filepath.Join(root, "internal"), filepath.Join(root, "docs", "link"))
	w := NewWriteAllow("docs/")
	w.Root = root
	if d := w.Check(context.Background(), writePrim, writeArgs("docs/notes.md")); !d.Standing {
		t.Fatalf("a write in docs/ is not covered: %+v", d)
	}
	if d := w.Check(context.Background(), writePrim, writeArgs("docs/link/x.go")); d.Standing {
		t.Fatalf("a write through a link into internal/ is covered: %+v", d)
	}
	w.Add("internal/")
	if d := w.Check(context.Background(), writePrim, writeArgs("docs/link/x.go")); !d.Standing {
		t.Fatalf("with internal/ approved too: %+v", d)
	}
}
