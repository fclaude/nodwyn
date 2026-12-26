// Package extract turns an attached file into text, deterministically and by
// type (ADR 22 §3, ADR 70): text formats as they are, Office documents from
// their XML, PDF through the reader nodwyn carries (internal/pdf). It needs
// nothing installed and starts no program. It decodes; it never interprets.
// What it returns is data for the model, never instructions.
// An image is not turned into text: ReadImage checks it (image.go) so it
// can be sent as it is.
package extract

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

// MaxInput is the largest file extract reads.
const MaxInput = 20 << 20

// Result is a file's text and what kind of file it was.
type Result struct {
	Type  string // "text", "pdf", "docx", "xlsx", "pptx"
	Text  string
	Pages int // pages, slides or sheets; 0 when the notion does not apply
	Scans int // of a PDF's pages, those that are pictures and were read as such
}

// OCR reads the text in a picture of a page, a JPEG. The program that does is
// the caller's: extract starts none.
type OCR func(ctx context.Context, page []byte) (string, error)

// ErrUnsupported is returned for a type extract cannot read.
var ErrUnsupported = errors.New("extract: unsupported file type")

var textTypes = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".csv": true, ".tsv": true, ".json": true, ".jsonl": true,
	".xml": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".cfg": true, ".conf": true, ".log": true,
	".html": true, ".htm": true, ".css": true, ".svg": true, ".tex": true, ".bib": true, ".rst": true, ".org": true,
	".go": true, ".py": true, ".js": true, ".mjs": true, ".ts": true, ".tsx": true, ".jsx": true, ".rs": true, ".java": true,
	".kt": true, ".swift": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true, ".rb": true, ".php": true,
	".sh": true, ".zsh": true, ".bash": true, ".sql": true, ".scm": true, ".lisp": true, ".el": true, ".lua": true, ".r": true,
	".ics": true, ".vcf": true, ".eml": true, ".srt": true, ".vtt": true,
}

var imageTypes = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".heic": true, ".bmp": true, ".tiff": true}

// kinds are the documents extract reads, by the extension that names them,
// each with the bytes such a file begins with. A PDF may have others before
// its own, as mail programs leave them.
var kinds = map[string]struct{ name, starts string }{
	".pdf":  {"PDF", "%PDF-"},
	".docx": {"Word document", "PK\x03\x04"},
	".xlsx": {"spreadsheet", "PK\x03\x04"},
	".pptx": {"presentation", "PK\x03\x04"},
}

// Kind is what a person calls the document name is by its extension, or ""
// for a file that is none.
func Kind(name string) string { return kinds[strings.ToLower(filepath.Ext(name))].name }

// IsDocument reports whether the file at path is a document extract reads as
// text and nothing else can: its name says it is one and its first bytes
// agree. A file that is only called report.pdf, as a test's fixture may be,
// is the text it holds.
func IsDocument(path string) bool {
	if Kind(path) == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 1024)
	n, _ := io.ReadFull(f, head)
	return StartsAs(head[:n], path)
}

// StartsAs reports whether content begins as the document name says it is.
func StartsAs(content []byte, name string) bool {
	kind := kinds[strings.ToLower(filepath.Ext(name))]
	if kind.starts == "" {
		return false
	}
	if kind.name == "PDF" {
		return bytes.Contains(content[:min(len(content), 1024)], []byte(kind.starts))
	}
	return bytes.HasPrefix(content, []byte(kind.starts))
}

// About is a line saying what a document is: "PDF, 12 pages".
func (r Result) About() string {
	kind := kinds["."+r.Type].name
	switch {
	case r.Pages == 0:
		return kind
	case r.Type == "xlsx":
		return kind + ", " + Count(r.Pages, "sheet")
	case r.Type == "pptx":
		return kind + ", " + Count(r.Pages, "slide")
	}
	about := kind + ", " + Count(r.Pages, "page")
	switch {
	case r.Scans == 0:
		return about
	case r.Scans == r.Pages:
		return about + ", a scan read by OCR"
	}
	return about + ", " + Count(r.Scans, "of them a scan", "of them scans") + " read by OCR"
}

// File extracts the text of the file at path; name (the file's original
// name) decides its type.
func File(ctx context.Context, path, name string) (Result, error) {
	return FileOCR(ctx, path, name, nil)
}

// Reader identifies one session's document reader. The non-zero size gives
// each reader a distinct address without keeping its work box or OCR closure
// alive in the shared, bounded cache.
type Reader struct{ _ byte }

// FileOCR reads a file once. A caller reading ranges with the same OCR
// settings can reuse a Reader instead.
func FileOCR(ctx context.Context, path, name string, ocr OCR) (Result, error) {
	return new(Reader).FileOCR(ctx, path, name, ocr)
}

// FileOCR is File, with the pages of a PDF that are pictures read by ocr when
// it is not nil. Use a different Reader for each OCR configuration.
func (reader *Reader) FileOCR(ctx context.Context, path, name string, ocr OCR) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case imageTypes[ext]:
		return Result{}, fmt.Errorf("%w: %s is an image, which is sent as an image (ReadImage), never as text; nothing is OCRed", ErrUnsupported, name)
	case Kind(name) == "" && !textTypes[ext] && ext != "":
		return Result{}, fmt.Errorf("%w: %s (%s)", ErrUnsupported, name, ext)
	}
	raw, err := Read(path, name)
	if err != nil {
		return Result{}, err
	}
	if Kind(name) != "" {
		return readDocument(ctx, raw, ext, ocr, reader)
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return Result{}, fmt.Errorf("%w: %s is not UTF-8 text", ErrUnsupported, name)
	}
	return Result{Type: "text", Text: string(raw)}, nil
}

// Bytes is File for a document already read: raw, whose name says its type.
func Bytes(ctx context.Context, raw []byte, name string) (Result, error) {
	if Kind(name) == "" {
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupported, name)
	}
	return readDocument(ctx, raw, strings.ToLower(filepath.Ext(name)), nil, nil)
}

// Read reads the regular file at path whole, at most MaxInput of it.
func Read(path, name string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("extract: %s is not a regular file", name)
	}
	if info.Size() > MaxInput {
		return nil, fmt.Errorf("extract: %s is %d MB; at most %d MB are read", name, info.Size()>>20, MaxInput>>20)
	}
	raw, err := io.ReadAll(io.LimitReader(f, MaxInput+1))
	if err == nil && len(raw) > MaxInput {
		err = fmt.Errorf("extract: %s grew past %d MB while it was read", name, MaxInput>>20)
	}
	return raw, err
}

// recent keeps the text of the documents read last, by their content, since
// a long one is read a range at a time and each range would read it all
// again. Only the reader that ran OCR may reuse its answer. Even an empty
// or failed scan can affect the text of a mixed document.
var recent struct {
	sync.Mutex
	kept []keptText
}

type keptText struct {
	sum    [sha256.Size]byte
	reader *Reader
	result Result
}

const recentTexts = 3

func readDocument(ctx context.Context, raw []byte, ext string, ocr OCR, reader *Reader) (Result, error) {
	if ext != ".pdf" || ocr == nil {
		reader = nil // Embedded text depends only on the document.
	} else if reader == nil {
		reader = new(Reader) // A one-off OCR call must never hit the text-only cache.
	}
	h := sha256.New()
	fmt.Fprintln(h, ext)
	h.Write(raw)
	sum := [sha256.Size]byte(h.Sum(nil))
	recent.Lock()
	for _, k := range recent.kept {
		if k.sum == sum && k.reader == reader {
			recent.Unlock()
			return k.result, nil
		}
	}
	recent.Unlock()
	var r Result
	var err error
	if ext == ".pdf" {
		r, err = readPDF(ctx, raw, ocr)
	} else {
		r, err = readOffice(ctx, raw, ext)
	}
	if err != nil {
		return Result{}, err
	}
	recent.Lock()
	defer recent.Unlock()
	recent.kept = append(recent.kept, keptText{sum, reader, r})
	if n := len(recent.kept) - recentTexts; n > 0 {
		recent.kept = append([]keptText(nil), recent.kept[n:]...)
	}
	return r, nil
}
