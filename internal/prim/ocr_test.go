package prim

import (
	"bytes"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/extract"
	"github.com/fclaude/nodwyn/internal/guard"
	nlog "github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// fakeTesseract answers as tesseract does, and keeps what it was asked.
func fakeTesseract(t *testing.T, says string) (program, dir string) {
	t.Helper()
	dir = t.TempDir()
	program = filepath.Join(dir, "tesseract")
	must.WriteFile(t, program, []byte(`#!/bin/sh
printf '%s\n' "$*" >> '`+dir+`/argv'
case "$1" in
--list-langs) printf 'List of available languages in "x" (4):\neng\nosd\npor\nzzz\n' ;;
*) env > '`+dir+`/env'; cat > '`+dir+`/page'; `+says+` ;;
esac
`), 0o755)
	return program, dir
}

// ocrHarness is newHarness with the program that reads scans set.
func ocrHarness(t *testing.T, tesseract string) *harness {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &harness{root: root, logBuf: &bytes.Buffer{}, answer: true, in: scheme.New()}
	o := DefaultOptions(root)
	o.Tesseract = tesseract
	if err := Register(h.in, o); err != nil {
		t.Fatal(err)
	}
	h.in.SetGate(guard.New(guard.AutoAllow, recorder{nlog.New(h.logBuf, "test")}, Checkers(o)...))
	return h
}

// A scan in the folder is read by tesseract where it is installed: a picture
// nodwyn drew on its standard input, fixed arguments, the scrubbed
// environment, and an answer that says a program guessed at the words.
func TestAScanInTheFolderIsReadByTesseract(t *testing.T) {
	t.Setenv("LANG", "pt_PT.UTF-8")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_CTYPE", "")
	t.Setenv("CANARY_TOKEN", "sk-canary-000")
	program, dir := fakeTesseract(t, `printf 'Invoice 42\nTotal 19.00\n\f'`)
	h := ocrHarness(t, program)
	must.WriteFile(t, filepath.Join(h.root, "-l evil.pdf"), document.PDF(nil, document.Lines("Typed page")), 0o644)
	got := h.mustEval(t, `(fs-read "-l evil.pdf")`).S
	want := "[PDF, 2 pages, 1 of them a scan read by OCR, as 8 lines of text]\n## Page 1\n[a scan, read by OCR: words and figures may be wrong]\nInvoice 42\nTotal 19.00\n\n## Page 2\nTyped page\n\n"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	if argv := read(t, dir, "argv"); argv != "--list-langs\nstdin stdout -l por+eng\n" {
		t.Errorf("run as %q", argv)
	}
	if page := read(t, dir, "page"); !strings.HasPrefix(page, "\xff\xd8\xff") {
		t.Error("it was not given the page's picture")
	}
	if env := read(t, dir, "env"); strings.Contains(env, "CANARY") {
		t.Errorf("it was given the environment:\n%s", env)
	}
}

// Searching a scan can warm the range cache. Another reader of the very
// same PDF may have a different program, language or work box.
func TestScanTextBelongsToTheReaderThatRanOCR(t *testing.T) {
	prepareSearchPDF(t)
	scan := document.PDF(nil, nil)
	for _, word := range []string{"North", "South"} {
		program, dir := fakeTesseract(t, "echo "+word)
		h := ocrHarness(t, program)
		must.WriteFile(t, filepath.Join(h.root, "scan.pdf"), scan, 0o644)
		got := grepResult(t, h.mustEval(t, `(index-grep "scan.pdf" "North|South")`))
		if len(got.Matches) != 2 || got.Matches[0].Text != word {
			t.Fatalf("want %q from this reader, got %+v", word, got.Matches)
		}
		if text := h.mustEval(t, `(fs-read "scan.pdf" 3 1)`).S; !strings.Contains(text, word) {
			t.Fatalf("range: %q", text)
		}
		if n := strings.Count(read(t, dir, "argv"), "stdin stdout"); n != 2 {
			t.Fatalf("read the two pages %d times in all", n)
		}
	}
}

// Without tesseract, or when it finds nothing or fails, the answer says so
// and what would help.
func TestAScanThatIsNotReadSaysWhy(t *testing.T) {
	empty, _ := fakeTesseract(t, `true`)
	broken, _ := fakeTesseract(t, `echo 'Error opening data file' >&2; exit 1`)
	for program, want := range map[string]string{
		"nodwyn-test-no-such-tesseract": "brew install tesseract",
		empty:                           "tesseract found none in them",
		broken:                          "tesseract failed: Error opening data file",
	} {
		h := ocrHarness(t, program)
		must.WriteFile(t, filepath.Join(h.root, "scan.pdf"), document.PDF(nil), 0o644)
		_, err := h.eval(t, `(fs-read "scan.pdf")`)
		if err == nil || !strings.Contains(err.Error(), "scan.pdf: this PDF is a scan: its 1 page holds a picture and no text") || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q: %v", want, err)
		}
	}
}

func TestOCRLanguages(t *testing.T) {
	list := "List of available languages (4):\ndeu\neng\nosd\npor\n"
	for locale, want := range map[string]string{"": "eng", "C C.UTF-8": "eng", "en_GB.UTF-8": "eng", "de_AT.UTF-8 pt_PT": "deu+por+eng", "fr_FR": "eng"} {
		if got := ocrLanguages(list, locale); got != want {
			t.Errorf("%q: %q, want %q", locale, got, want)
		}
	}
	if got := ocrLanguages("List (2):\nosd\njpn\n", "en_GB"); got != "jpn" {
		t.Errorf("only jpn installed: %q", got)
	}
}

// With the real tesseract, when it is installed: print drawn as a picture is
// read.
func TestRealTesseractReadsAPicture(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract is not installed")
	}
	h := ocrHarness(t, "")
	pages, _, err := extract.Pages(context.Background(), document.PDF(document.Lines("INVOICE FORTY TWO", "Total due nineteen euros")), 0, 1, 1600)
	if err != nil {
		t.Fatal(err)
	}
	must.WriteFile(t, filepath.Join(h.root, "scan.pdf"), document.Picture(pages[0].JPEG, pages[0].Width, pages[0].Height), 0o644)
	got := h.mustEval(t, `(fs-read "scan.pdf")`).S
	if !strings.Contains(got, "INVOICE FORTY TWO") || !strings.Contains(got, "nineteen euros") || !strings.Contains(got, "PDF, 1 page, a scan read by OCR") {
		t.Fatalf("read:\n%s", got)
	}
}
