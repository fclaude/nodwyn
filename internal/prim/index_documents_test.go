package prim

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/pdf"
	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// The first PDF compiles the reader. In parallel race shards that can
// take longer than the entire ten seconds a refresh gets to read files.
func prepareSearchPDF(t *testing.T) {
	t.Helper()
	if err := pdf.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A directory search skips documents by default (ADR 70). It starts no
// OCR for a scan, and says how many it left out, so that no match in a folder
// of contracts is not read as none of them saying it. A file only named as a
// document is the text it holds, and is searched.
func TestSearchSkipsDocumentsUnlessNamed(t *testing.T) {
	prepareSearchPDF(t)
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
	if got = grepResult(t, h.mustEval(t, `(index-grep "report.pdf" "needle")`)); len(got.Matches) != 1 || got.Matches[0].Line != 1 || got.Matches[0].Text != "the needle" || !strings.Contains(got.Note, "extracted") {
		t.Fatalf("a document named: %+v", got)
	}
	if got = grepResult(t, h.mustEval(t, `(index-grep "." "needle" "*.md")`)); got.Note != "" {
		t.Fatalf("a search that met no document speaks of one: %q", got.Note)
	}
	got = grepResult(t, h.mustEval(t, `(index-grep "." "needle" "" 1 "text")`))
	if got.Files < 3 || len(got.Matches) != 3 || !strings.Contains(got.Note, "1 document could not be read") {
		t.Fatalf("only documents with text: %+v", got)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Fatalf("a search ran tesseract (%v)", err)
	}
	if got = grepResult(t, h.mustEval(t, `(index-grep "scan.pdf" "needle")`)); len(got.Matches) != 1 || got.Matches[0].Line != 2 {
		t.Fatalf("an explicit scan: %+v", got)
	}
}

// A search by path can include a document without changing future
// searches. A document can take the place of a text file already indexed.
func TestTheRepositoryIndexSearchesNamedDocuments(t *testing.T) {
	prepareSearchPDF(t)
	root := indexRepo(t)
	h := newIndexHarness(t, root, t.TempDir())
	must.WriteFile(t, filepath.Join(root, "report.pdf"), document.PDF(document.Lines("quarterlyneedle")), 0o644)
	must.WriteFile(t, filepath.Join(root, "draft.pdf"), []byte("quarterlyneedle in plain text\n"), 0o644)
	if got := h.eval(t, `(index-search "quarterlyneedle" "repo")`); !strings.Contains(got, "draft.pdf:1-1") || strings.Contains(got, "report.pdf") {
		t.Fatalf("the search: %q", got)
	}
	must.WriteFile(t, filepath.Join(root, "draft.pdf"), document.PDF(document.Lines("quarterlyneedle")), 0o644)
	if got := h.eval(t, `(index-search "quarterlyneedle" "repo" 8 "draft.pdf")`); !strings.Contains(got, "draft.pdf:1-2: quarterlyneedle") || strings.Contains(got, "report.pdf") {
		t.Fatalf("named PDF: %q", got)
	}
	if got := h.eval(t, `(index-search "quarterlyneedle" "repo")`); !strings.HasPrefix(got, "No chunk of the 5 files") {
		t.Fatalf("after the draft became a document: %q", got)
	}
}

// A document's own descriptive header must not be matched or counted
// as a line. The number returned is the line a ranged fs-read returns.
func TestDocumentMatchesAreLinesOfExtractedText(t *testing.T) {
	prepareSearchPDF(t)
	h := newHarness(t)
	for name, data := range map[string][]byte{
		"page.pdf":    document.PDF(document.Lines("first", "needle")),
		"letter.docx": document.Docx("first", "needle"),
		"values.xlsx": document.Xlsx(document.Sheet{Name: "Bills", Rows: [][]string{{"first"}, {"needle"}}}),
		"deck.pptx":   document.Zip(map[string]string{"ppt/slides/slide1.xml": `<p:sld><a:p><a:r><a:t>needle</a:t></a:r></a:p></p:sld>`}),
	} {
		must.WriteFile(t, filepath.Join(h.root, name), data, 0o644)
	}
	v := h.mustEval(t, `(index-grep "." "needle|lines of text" "*.{pdf,docx,xlsx,pptx}" 1 "text")`)
	got := grepResult(t, v)
	if !v.Taint.Has(scheme.TagFile) || len(got.Matches) != 4 || got.Skipped != 0 {
		t.Fatalf("all four formats, tainted as files: %+v", got)
	}
	for _, m := range got.Matches {
		more := h.mustEval(t, fmt.Sprintf("(fs-read %q %d 1)", m.Path, m.Line))
		if !strings.Contains(more.S, "needle") || !strings.Contains(m.Text, "needle") || strings.Contains(strings.Join(m.Before, " "), "lines of text") {
			t.Fatalf("%+v read back as %q", m, more.S)
		}
	}
}

func TestDocumentSearchOnlyRunsOCRWhereAsked(t *testing.T) {
	prepareSearchPDF(t)
	root := indexRepo(t)
	bin, ran := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	must.WriteFile(t, filepath.Join(bin, "tesseract"), []byte("#!/bin/sh\n: > '"+ran+"'\necho scanneedle\n"), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	must.WriteFile(t, filepath.Join(root, "scan.pdf"), document.PDF(nil), 0o644)
	must.WriteFile(t, filepath.Join(root, "docs", "letter.docx"), document.Docx("first line", "monthlyreport"), 0o644)
	h := newIndexHarness(t, root, t.TempDir())
	h.eval(t, `(index-update "docs" "ocr")`)
	if got := h.eval(t, `(index-search "monthlyreport" "repo" 8 "docs" "ocr")`); !strings.Contains(got, "letter.docx:1-2:") || !strings.Contains(got, "2: monthlyreport") {
		t.Fatalf("indexed and read from the right range: %q", got)
	}
	if _, err := os.Stat(ran); !os.IsNotExist(err) {
		t.Fatalf("a scan outside the given directory ran tesseract: %v", err)
	}
	if got := h.eval(t, `(index-search "scanneedle" "repo" 8 "" "ocr")`); !strings.Contains(got, "2: scanneedle") {
		t.Fatalf("scan with OCR: %q", got)
	}
	if _, err := os.Stat(ran); err != nil {
		t.Fatal(err)
	}
	if got := h.eval(t, `(index-search "scanneedle" "repo" 8 "" "text")`); strings.Contains(got, "scanneedle") || !strings.Contains(got, "could not be read") {
		t.Fatalf("text mode after OCR: %q", got)
	}
}

func TestDocumentSearchLimitsConversionAndChecksEachRead(t *testing.T) {
	root := indexRepo(t)
	for i := 0; i < 21; i++ {
		must.WriteFile(t, filepath.Join(root, fmt.Sprintf("%02d.docx", i)), document.Docx("quarterlyneedle"), 0o644)
	}
	h := newIndexHarness(t, root, t.TempDir())
	v, err := h.in.EvalString(scheme.WithOrigin(context.Background(), scheme.OriginModel), `(index-grep "." "quarterlyneedle" "*.docx" 0 "text")`)
	if err != nil {
		t.Fatal(err)
	}
	if got := grepResult(t, v); !got.Truncated || len(got.Matches) != 20 || got.Skipped != 1 || !strings.Contains(got.Note, "limit") {
		t.Fatalf("a bounded directory search: %+v", got)
	}
	if got := h.eval(t, `(index-update "" "text")`); !strings.Contains(got, "1 document beyond the limit") {
		t.Fatal(got)
	}
	if got := h.eval(t, `(index-search "quarterlyneedle" "repo" 8 "20.docx" "text")`); !strings.Contains(got, "20.docx:1-1") {
		t.Fatal(got)
	}
	strict := newIndexHarness(t, root, h.dir, pathChecker{"20.docx", guard.Deny})
	_, err = strict.in.EvalString(scheme.WithOrigin(context.Background(), scheme.OriginModel), `(index-search "quarterlyneedle" "repo" 8 "20.docx" "text")`)
	if err == nil || !strings.Contains(err.Error(), "a checker of 20.docx") {
		t.Fatalf("cached hit bypassed the guard: %v", err)
	}
}
