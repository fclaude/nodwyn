package prim

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/extract"
)

// Document conversion is the expensive part of a search (ADR 70). A named
// file gets the same treatment as fs-read. A directory needs a choice, on
// each call, and that choice only applies below the path given.
const documentLimit = 20

var documentsParam = scheme.Param{
	Name: "documents", Type: "string", Optional: true,
	Doc: `"skip" (default for directories), "text" (PDF, .docx, .xlsx, .pptx), or "ocr" (also local tesseract for scans, default for a named file). At most 20 new documents per call. Lines refer to extracted text.`,
}

type documentSearch struct {
	path, mode                      string
	skipped, tried, limited, failed int
}

func searchDocuments(c *scheme.Call, i int, path string) (*documentSearch, error) {
	d := &documentSearch{path: path}
	if len(c.Args) > i {
		mode, err := c.String(i)
		if err != nil {
			return nil, err
		}
		switch mode {
		case "skip", "text", "ocr":
			d.mode = mode
		default:
			return nil, fmt.Errorf(`documents must be "skip", "text" or "ocr", got %q`, mode)
		}
	}
	return d, nil
}

// modeFor is called only for a document. A repository refresh also visits
// paths outside the query. They must never trigger conversion.
func (d *documentSearch) modeFor(path string) string {
	if path != d.path && !strings.HasPrefix(path, strings.TrimSuffix(d.path, string(filepath.Separator))+string(filepath.Separator)) {
		return "skip"
	}
	if d.mode == "" && path == d.path {
		return "ocr"
	}
	if d.mode == "" || d.mode == "skip" {
		d.skipped++
		return "skip"
	}
	return d.mode
}

func (d *documentSearch) take() bool {
	if d.tried == documentLimit {
		d.limited++
		return false
	}
	d.tried++
	return true
}

func (d *documentSearch) note() string {
	var notes []string
	if d.skipped != 0 {
		notes = append(notes, extract.Count(d.skipped, "document")+` skipped: name a file with fs-read or set documents to "text" or "ocr" to search a folder`)
	}
	if d.limited != 0 {
		notes = append(notes, fmt.Sprintf("%s beyond the limit of %d conversions: narrow the path", extract.Count(d.limited, "document"), documentLimit))
	}
	if d.failed != 0 {
		notes = append(notes, extract.Count(d.failed, "document")+` could not be read: try fs-read for details or "ocr" for scans`)
	}
	return strings.Join(notes, "; ")
}

// A search still calls fs-read through the interpreter and every guard.
// Only the nested read knows it should omit the description above line 1
// and whether it may run tesseract. The default here is also a backstop
// for a text file replaced by a document between discovery and the read.
type documentReadKey struct{}

func searchRead(ctx context.Context, c *scheme.Call, read *scheme.Prim, path, mode string, args ...scheme.Value) (scheme.Value, error) {
	return c.In.Apply(context.WithValue(ctx, documentReadKey{}, mode), scheme.Value{Kind: scheme.KPrim, Prim: read}, append([]scheme.Value{scheme.Str(path)}, args...))
}
