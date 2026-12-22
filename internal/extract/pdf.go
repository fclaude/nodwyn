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

	// Reading a scan takes a second or two a page, by a program.
	ocrTime     = 3 * time.Minute
	maxOCRPages = 50
	ocrSide     = 2339
)

// ScanError is a PDF with no text on any page: pictures of pages. It is
// ErrUnsupported to a caller that asks no further; one that does can have
// the pages drawn.
type ScanError struct {
	Pages int
	// OCR is why reading them as pictures failed, when it was tried and did.
	OCR error
}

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

// Count is n of what is named: "1 page", "3 pages", or the plural given.
func Count(n int, what string, plural ...string) string {
	switch {
	case n == 1:
		return "1 " + what
	case len(plural) > 0:
		return fmt.Sprintf("%d %s", n, plural[0])
	}
	return fmt.Sprintf("%d %ss", n, what)
}

// readPDF reads each page's text under a heading with its number, as slides
// have, so that an answer can say which page it is from. A page without text
// is a picture, or a scan of one: ocr reads it when there is one, and it says
// so when there is not.
func readPDF(ctx context.Context, data []byte, ocr OCR) (Result, error) {
	if err := pdf.Ready(ctx); err != nil {
		return Result{}, err
	}
	limit := pdfTime
	if ocr != nil {
		limit = ocrTime
	}
	bounded, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	doc, err := pdf.Open(bounded, data)
	if err != nil {
		return Result{}, pdfError(ctx, err, limit)
	}
	defer doc.Close()
	var b strings.Builder
	pages, read, texts, faults, scans, pictures, why := doc.Pages(), 0, 0, 0, 0, 0, ""
	var ocrFault error
	for ; read < pages; read++ {
		if read == maxPDFPages {
			why = fmt.Sprintf("at most %d are read", maxPDFPages)
			break
		}
		text, err := doc.Text(read)
		if err == nil && strings.TrimSpace(text) == "" {
			pictures++
			switch {
			case ocr == nil:
				text = "[no text on this page: a picture, or a scan]\n"
			case pictures > maxOCRPages:
				text = fmt.Sprintf("[no text on this page: a scan, not read, since at most %d are]\n", maxOCRPages)
			default:
				var said string
				if said, err = readScan(bounded, doc, read, ocr); err == nil && strings.TrimSpace(said) != "" {
					// A person asked what a scan says is told that a program
					// guessed at it.
					text = "[a scan, read by OCR: words and figures may be wrong]\n" + said
					texts, scans = texts+1, scans+1
				} else {
					if err != nil {
						ocrFault = err
					}
					text = "[no text on this page, and none found in its picture]\n"
				}
			}
		} else if err == nil {
			texts++
		}
		switch {
		case err != nil && ctx.Err() != nil:
			return Result{}, ctx.Err()
		case err != nil && bounded.Err() != nil:
			if texts == 0 {
				return Result{}, pdfError(ctx, bounded.Err(), limit)
			}
			why = fmt.Sprintf("reading them took more than %d seconds", int(limit.Seconds()))
		case err != nil:
			// One page that does not read leaves the others.
			faults++
			text = "[this page could not be read: " + err.Error() + "]\n"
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
	case pages == 0 || faults > 0 && pictures == 0:
		return Result{}, pdfError(ctx, pdf.ErrDamaged, limit)
	default:
		return Result{}, &ScanError{Pages: pages, OCR: ocrFault}
	}
	if why != "" {
		fmt.Fprintf(&b, "[pages %d to %d are not shown: %s]\n", read+1, pages, why)
	}
	return Result{Type: "pdf", Text: strings.ToValidUTF8(b.String(), "\ufffd"), Pages: pages, Scans: scans}, nil
}

// readScan has ocr read a drawing of page i, as sharp as a program that
// reads print wants it: 200 dots to the inch of an A4 page.
func readScan(ctx context.Context, doc *pdf.Doc, i int, ocr OCR) (string, error) {
	page, err := doc.Render(i, ocrSide)
	if err != nil {
		return "", err
	}
	text, err := ocr(ctx, page.JPEG)
	if err != nil {
		return "", err
	}
	return strings.TrimRight(strings.ReplaceAll(text, "\f", "\n"), "\n ") + "\n", nil
}

// Page is a page of a PDF as a picture.
type Page struct {
	JPEG          []byte
	Width, Height int
}

// Pages draws a PDF's pages from the first (0), at most count of them and
// side pixels high or wide, and says how many it has.
func Pages(ctx context.Context, data []byte, first, count, side int) ([]Page, int, error) {
	if err := pdf.Ready(ctx); err != nil {
		return nil, 0, err
	}
	bounded, cancel := context.WithTimeout(ctx, pdfTime)
	defer cancel()
	doc, err := pdf.Open(bounded, data)
	if err != nil {
		return nil, 0, pdfError(ctx, err, pdfTime)
	}
	defer doc.Close()
	var out []Page
	for i := first; i < min(first+count, doc.Pages()); i++ {
		img, err := doc.Render(i, side)
		if err != nil {
			return nil, doc.Pages(), pdfError(ctx, err, pdfTime)
		}
		out = append(out, Page(img))
	}
	return out, doc.Pages(), nil
}

// pdfError says what a person can do about a PDF that did not open.
func pdfError(ctx context.Context, err error, limit time.Duration) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("extract: this PDF took more than %d seconds to read, so it was stopped", int(limit.Seconds()))
	case errors.Is(err, pdf.ErrPassword):
		return unreadable{fmt.Errorf("%w: save a copy without one", err)}
	case errors.Is(err, pdf.ErrDamaged):
		return unreadable{err}
	}
	return fmt.Errorf("extract: %w", err)
}
