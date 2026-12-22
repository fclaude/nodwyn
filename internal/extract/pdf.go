package extract

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/pdf"
)

// What reading one PDF may take. A document past a bound is read up to it,
// and its text says where it stops: the first two thousand pages of a long
// one are worth more than a refusal.
const (
	pdfTime     = 30 * time.Second
	maxPDFPages = 2000
	// maxText is the most text one document gives. Compressed XML and a
	// string many cells name both unpack to far more than the file.
	maxText = 8 << 20
)

// ScanError is a PDF with no text on any page: pictures of pages. It is
// ErrUnsupported to a caller that asks no further; one that does can have
// the pages drawn.
type ScanError struct{ Pages int }

func (e *ScanError) Error() string {
	hold := "hold pictures and no text"
	if e.Pages == 1 {
		hold = "holds a picture and no text"
	}
	return fmt.Sprintf("this PDF is a scan: its %s %s", Count(e.Pages, "page"), hold)
}

func (e *ScanError) Unwrap() error { return ErrUnsupported }

// unreadable is a document that cannot be read as it is, in its own words:
// ErrUnsupported without that error's, which speak of a type.
type unreadable struct{ error }

func (u unreadable) Is(target error) bool { return target == ErrUnsupported }
func (u unreadable) Unwrap() error        { return u.error }

// Count is n of what is named: "1 page", "3 pages".
func Count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// readPDF reads each page's text under a heading with its number, as slides
// have, so that an answer can say which page it is from. A page without text
// says so: in a document that has some elsewhere, it is a picture or a scan
// of one.
func readPDF(ctx context.Context, data []byte) (Result, error) {
	bounded, cancel := context.WithTimeout(ctx, pdfTime)
	defer cancel()
	doc, err := pdf.Open(bounded, data)
	if err != nil {
		return Result{}, pdfError(ctx, err)
	}
	defer doc.Close()
	var b strings.Builder
	pages, read, texts, faults, why := doc.Pages(), 0, 0, 0, ""
	for ; read < pages; read++ {
		if read == maxPDFPages {
			why = fmt.Sprintf("at most %d are read", maxPDFPages)
			break
		}
		text, err := doc.Text(read)
		switch {
		case err != nil && ctx.Err() != nil:
			return Result{}, ctx.Err()
		case errors.Is(err, context.DeadlineExceeded):
			if texts == 0 {
				return Result{}, pdfError(ctx, err)
			}
			why = fmt.Sprintf("reading them took more than %d seconds", int(pdfTime.Seconds()))
		case err != nil:
			// One page that does not read leaves the others.
			faults++
			text = "[this page could not be read: " + err.Error() + "]\n"
		case strings.TrimSpace(text) == "":
			text = "[no text on this page: a picture, or a scan]\n"
		default:
			texts++
		}
		if why == "" && b.Len()+len(text) > maxText {
			why = fmt.Sprintf("the text before them is %d MB", b.Len()>>20)
		}
		if why != "" {
			break
		}
		if pages > 1 {
			fmt.Fprintf(&b, "## Page %d\n", read+1)
		}
		b.WriteString(text)
		b.WriteByte('\n')
	}
	switch {
	case texts > 0:
	case pages == 0 || faults > 0:
		return Result{}, pdfError(ctx, pdf.ErrDamaged)
	default:
		return Result{}, &ScanError{Pages: pages}
	}
	if why != "" {
		fmt.Fprintf(&b, "[pages %d to %d are not shown: %s]\n", read+1, pages, why)
	}
	return Result{Type: "pdf", Text: strings.ToValidUTF8(b.String(), "\ufffd"), Pages: pages}, nil
}

// pdfError says what a person can do about a PDF that did not open.
func pdfError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("extract: this PDF took more than %d seconds to read, so it was stopped", int(pdfTime.Seconds()))
	case errors.Is(err, pdf.ErrPassword):
		return unreadable{fmt.Errorf("%w: save a copy without one", err)}
	case errors.Is(err, pdf.ErrDamaged):
		return unreadable{err}
	}
	return fmt.Errorf("extract: %w", err)
}
