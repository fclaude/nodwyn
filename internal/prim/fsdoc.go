package prim

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/extract"
)

// A document in the folder is read by the tool that reads its text files
// (ADR 70 §2): the model asks for a path, and has already passed every check
// a read passes when this runs, the denylist, the pin and the mounts, and
// what it returns is redacted and tainted as any file's text is.

// behind is the file a path names, past a link: a link called latest to
// report.pdf is a PDF. The guard has judged where it leads.
func behind(abs string) string {
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

// readDocumentText is what fs-read returns for a document: a line saying
// what it is and how many lines its text has, and the text, whole or the
// range asked for.
func readDocumentText(c *scheme.Call, o Options, abs string, reader *extract.Reader) (string, error) {
	start, count, ranged, err := readRange(c)
	if err != nil {
		return "", err
	}
	file := behind(abs)
	mode, searching := c.Ctx.Value(documentReadKey{}).(string)
	if searching && mode != "ocr" && mode != "text" {
		return "", fmt.Errorf("%s became a document during search", c.Args[0].S)
	}
	var ocr extract.OCR
	if !searching || mode == "ocr" {
		ocr = OCR(o)
	}
	r, err := reader.FileOCR(c.Ctx, file, filepath.Base(file), ocr)
	if err != nil {
		return "", documentError(c.Args[0].S, err, ocr != nil)
	}
	head := ""
	if !searching {
		head = fmt.Sprintf("[%s, as %s of text]\n", r.About(), extract.Count(lineCount(r.Text), "line"))
	}
	if !ranged {
		if int64(len(r.Text)) > o.MaxReadBytes {
			return "", fmt.Errorf("%s holds %d bytes of text; fs-read reads at most %d at once: read it in ranges with start and count", c.Args[0].S, len(r.Text), o.MaxReadBytes)
		}
		return head + r.Text, nil
	}
	budget := o.MaxRangeBytes
	if o.RangeBytes != nil {
		budget = o.RangeBytes()
	}
	text, err := ReadLines(strings.NewReader(r.Text), c.Args[0].S, start, count, budget)
	if err != nil {
		return "", err
	}
	return head + text, nil
}

func lineCount(s string) int {
	n := strings.Count(s, "\n")
	if s != "" && !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}

// documentError names the file and, for a scan, says what would read it.
func documentError(name string, err error, ocr bool) error {
	var scan *extract.ScanError
	switch {
	case errors.As(err, &scan) && scan.OCR != nil:
		return fmt.Errorf("%s: %w, and reading them failed: %w", name, err, scan.OCR)
	case errors.As(err, &scan) && ocr:
		return fmt.Errorf("%s: %w, and tesseract found none in them", name, err)
	case errors.As(err, &scan):
		return fmt.Errorf("%s: %w. tesseract would read it, and is not installed here (brew install tesseract, apt install tesseract-ocr); or the person can attach the file, and its pages go to a model that takes images once they say yes", name, err)
	}
	return fmt.Errorf("%s: %s", name, strings.TrimPrefix(err.Error(), "extract: "))
}

// documentNotText refuses an edit of a document: the text the model read is
// not the file's bytes, and a write of it would leave a file nothing opens.
func documentNotText(name, abs string) error {
	abs = behind(abs)
	if !extract.IsDocument(abs) {
		return nil
	}
	return fmt.Errorf("%s is a %s, not a text file: its text cannot be edited in place, and writing text over it would destroy it. Write the new version as Markdown and make a .docx of it with doc-export, or change it with a program that writes this format", name, extract.Kind(abs))
}

// notADocument refuses a write that would leave a document's name on a file
// that is not one: over a document that is there, or as a new one, since
// text is no Word file whatever it is called. A new PDF typed out as one,
// which a small one can be, is written.
func notADocument(name, abs, content string) error {
	if err := documentNotText(name, abs); err != nil {
		return err
	}
	abs = behind(abs)
	kind := extract.Kind(abs)
	if kind == "" || extract.StartsAs([]byte(content), abs) {
		return nil
	}
	return fmt.Errorf("%s would not open: fs-write writes text, and a %s is not. Write it as Markdown and make a .docx of it with doc-export", name, kind)
}
