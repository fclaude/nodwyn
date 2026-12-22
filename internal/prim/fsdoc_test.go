package prim

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// A document in the folder is read by fs-read as its text, headed by what it
// is and paged like any file, with no program installed.
func TestReadDocuments(t *testing.T) {
	t.Setenv("PATH", "")
	h := newHarness(t)
	must.WriteFile(t, filepath.Join(h.root, "report.pdf"), document.PDF(document.Lines("Revenue grew", "Costs did not"), document.Lines("Appendix")), 0o644)
	must.WriteFile(t, filepath.Join(h.root, "Letter.DOCX"), document.Docx("Dear Ada,", "Yours"), 0o644)
	must.WriteFile(t, filepath.Join(h.root, "books.xlsx"), document.Xlsx(document.Sheet{Name: "Shelf", Rows: [][]string{{"Title", "Year"}, {"Emma", "1815"}}}), 0o644)
	must.WriteFile(t, filepath.Join(h.root, "only-named.pdf"), []byte("plain text\n"), 0o644)
	must.Symlink(t, filepath.Join(h.root, "report.pdf"), filepath.Join(h.root, "latest"))
	pdf := "## Page 1\nRevenue grew\nCosts did not\n\n## Page 2\nAppendix\n\n"
	for src, want := range map[string]string{
		`(fs-read "report.pdf")`:     "[PDF, 2 pages, as 7 lines of text]\n" + pdf,
		`(fs-read "latest")`:         "[PDF, 2 pages, as 7 lines of text]\n" + pdf,
		`(fs-read "report.pdf" 5 2)`: "[PDF, 2 pages, as 7 lines of text]\n[lines 5-6 of 7]\n## Page 2\nAppendix\n",
		`(fs-read "Letter.DOCX")`:    "[Word document, as 2 lines of text]\nDear Ada,\nYours\n",
		`(fs-read "books.xlsx")`:     "[spreadsheet, 1 sheet, as 4 lines of text]\n## Shelf\n1: Title\tYear\n2: Emma\t1815\n\n",
		`(fs-read "only-named.pdf")`: "plain text\n",
	} {
		v, err := h.eval(t, src)
		if err != nil || v.S != want {
			t.Errorf("%s:\n%q (%v)\nwant\n%q", src, v.S, err, want)
		}
		if !v.Taint.Has(scheme.TagFile) {
			t.Errorf("%s: the text is not tainted as a file's: %v", src, v.Taint)
		}
	}
	must.WriteFile(t, filepath.Join(h.root, "scan.pdf"), document.PDF(nil), 0o644) // and no tesseract, by the empty PATH
	must.WriteFile(t, filepath.Join(h.root, "locked.pdf"), document.Locked(), 0o644)
	for name, want := range map[string]string{"scan.pdf": "scan.pdf: this PDF is a scan", "locked.pdf": "locked.pdf: this PDF asks for a password"} {
		if _, err := h.eval(t, `(fs-read "`+name+`")`); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The text of a document is not its bytes: an edit or a write of text would
// leave a file nothing opens, so both are refused and the file is as it was.
func TestADocumentIsNotWrittenAsText(t *testing.T) {
	h := newHarness(t)
	h.answer = true
	letter := document.Docx("Dear Ada,")
	path := filepath.Join(h.root, "letter.docx")
	must.WriteFile(t, path, letter, 0o644)
	for _, src := range []string{
		`(fs-edit "letter.docx" "Dear Ada," "Dear Grace,")`,
		`(fs-edit "letter.docx" "PK" "XX" #t)`,
		`(fs-write "letter.docx" "Dear Grace,")`,
		`(fs-write "new.docx" "Dear Grace,")`,
		`(fs-write "new.xlsx" "a,b")`,
	} {
		if _, err := h.eval(t, src); err == nil || !strings.Contains(err.Error(), "doc-export") {
			t.Errorf("%s: %v", src, err)
		}
	}
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, letter) {
		t.Fatalf("the letter was changed (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(h.root, "new.docx")); err == nil {
		t.Fatal("new.docx was written")
	}
	// The confirm says the same rather than showing a diff of the bytes.
	for _, p := range h.prompts {
		if strings.Contains(p.Detail, "PK") || !strings.Contains(p.Detail, "would fail") {
			t.Errorf("the confirm shows %q", p.Detail)
		}
	}
	if len(h.prompts) == 0 {
		t.Fatal("no confirm was asked, so none was checked")
	}
	h.mustEval(t, `(fs-write "tiny.pdf" "%PDF-1.4\n%%EOF")`)
}
