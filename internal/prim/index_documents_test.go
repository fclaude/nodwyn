package prim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// A search does not look inside documents (ADR 70): it opens none, starts no
// OCR for a scan, and says how many it left out, so that no match in a folder
// of contracts is not read as none of them saying it. A file only named as a
// document is the text it holds, and is searched.
func TestASearchLeavesDocumentsOut(t *testing.T) {
	h := newHarness(t)
	ran := filepath.Join(t.TempDir(), "ran")
	bin := t.TempDir()
	must.WriteFile(t, filepath.Join(bin, "tesseract"), []byte("#!/bin/sh\n: > '"+ran+"'\necho needle\n"), 0o755)
	t.Setenv("PATH", bin)
	must.WriteFile(t, filepath.Join(h.root, "report.pdf"), document.PDF(document.Lines("the needle")), 0o644)
	must.WriteFile(t, filepath.Join(h.root, "scan.pdf"), document.PDF(nil), 0o644)
	must.WriteFile(t, filepath.Join(h.root, "letter.docx"), document.Docx("a needle"), 0o644)
	must.WriteFile(t, filepath.Join(h.root, "fixture.pdf"), []byte("one\na needle in text\n"), 0o644)
	got := grepResult(t, h.mustEval(t, `(index-grep "." "needle")`))
	if len(got.Matches) != 1 || got.Matches[0].Path != "fixture.pdf" || got.Matches[0].Line != 2 {
		t.Fatalf("matches: %+v", got.Matches)
	}
	if !strings.HasPrefix(got.Note, "3 documents ") || !strings.Contains(got.Note, "fs-read") {
		t.Fatalf("the search does not say what it left out: %q", got.Note)
	}
	if got = grepResult(t, h.mustEval(t, `(index-grep "report.pdf" "needle")`)); len(got.Matches) != 0 || !strings.HasPrefix(got.Note, "1 document ") {
		t.Fatalf("a document named: %+v", got)
	}
	if got = grepResult(t, h.mustEval(t, `(index-grep "." "needle" "*.md")`)); got.Note != "" {
		t.Fatalf("a search that met no document speaks of one: %q", got.Note)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Fatalf("a search ran tesseract (%v)", err)
	}
}

// The repository's index holds no document either, and drops one that took
// the place of a text file it had read.
func TestTheRepositoryIndexHoldsNoDocument(t *testing.T) {
	root := indexRepo(t)
	h := newIndexHarness(t, root, t.TempDir())
	must.WriteFile(t, filepath.Join(root, "report.pdf"), document.PDF(document.Lines("quarterlyneedle")), 0o644)
	must.WriteFile(t, filepath.Join(root, "draft.pdf"), []byte("quarterlyneedle in plain text\n"), 0o644)
	if got := h.eval(t, `(index-search "quarterlyneedle" "repo")`); !strings.Contains(got, "draft.pdf:1-1") || strings.Contains(got, "report.pdf") {
		t.Fatalf("the search: %q", got)
	}
	must.WriteFile(t, filepath.Join(root, "draft.pdf"), document.PDF(document.Lines("quarterlyneedle")), 0o644)
	if got := h.eval(t, `(index-search "quarterlyneedle" "repo")`); !strings.HasPrefix(got, "No chunk of the 5 files") {
		t.Fatalf("after the draft became a document: %q", got)
	}
}
