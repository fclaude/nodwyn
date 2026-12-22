// Package pdf reads PDF files with nothing installed (ADR 70): the text of
// a page as it is laid out, and a page drawn as an image. It runs PDFium,
// compiled to WebAssembly, in wazero, which is pure Go: no cgo, no program
// started, no library of the system.
//
// A PDF is hostile input, and a parser of one in C++ is where the faults
// are. The sandbox is what holds here, not the parser: the module sees no
// file, no network and no environment (it is given the document's bytes and
// a clock), its memory is its own and is bounded, and each document has a
// fresh copy of it, stopped when its time is up. What it returns is data.
//
// Nothing is loaded until the first PDF is read: the module is a constant
// in the binary, and compiling it, some 0.4 s, happens then, once.
package pdf

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"sync"

	pdfium "github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	pdfiumerrors "github.com/klippa-app/go-pdfium/errors"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/experimental"
)

const (
	// maxMemoryPages bounds one document's memory: 512 MB, in WebAssembly's
	// pages of 64 KB. A 20 MB file of photographs takes about half of it.
	maxMemoryPages = 8192
	// maxOpen is how many documents are open at once, over every session:
	// more wait, so what reading PDFs takes from the daemon is bounded too.
	maxOpen = 2
	// maxPageChars is the most characters read of one page. A dense page of
	// a newspaper has some 20,000; each takes about 100 bytes here.
	maxPageChars = 200_000
	// jpegQuality is what a page is drawn at: text stays sharp, and a page
	// is a few hundred KB.
	jpegQuality = 85
)

var (
	// ErrPassword is a document that asks for a password.
	ErrPassword = errors.New("this PDF asks for a password")
	// ErrDamaged is a file that does not read as a PDF.
	ErrDamaged = errors.New("this file does not read as a PDF: it is damaged, or not one")
	// ErrDense is a page with more characters than are read of one.
	ErrDense = fmt.Errorf("this page holds more than %d characters", maxPageChars)
)

// start compiles the module, once for the process. The compiled code is kept:
// a daemon that has read one PDF reads others.
var start = sync.OnceValues(func() (pdfium.Pool, error) {
	ctx := experimental.WithCompilationWorkers(context.Background(), min(4, runtime.GOMAXPROCS(0)))
	return webassembly.Init(webassembly.Config{
		Context:  ctx,
		MaxTotal: -1, // slots bounds it
		// No file: go-pdfium would otherwise mount the whole disk.
		FSConfig: wazero.NewFSConfig(),
		Stdout:   io.Discard,
		Stderr:   io.Discard,
		RuntimeConfig: wazero.NewRuntimeConfig().
			// PDFium's module is built with exceptions for its setjmp.
			WithCoreFeatures(api.CoreFeaturesV2 | experimental.CoreFeaturesExceptionHandling).
			// What lets a document that never ends be stopped.
			WithCloseOnContextDone(true).
			WithMemoryLimitPages(maxMemoryPages),
	})
})

// slots bounds the documents open at once. go-pdfium's own pool would, but a
// caller that finds it full just as another lets go is not woken there, and
// waits until its time is up.
var slots = make(chan struct{}, maxOpen)

// Doc is an open document. It is used by one goroutine, and closed.
type Doc struct {
	ctx   context.Context
	in    pdfium.Pdfium
	doc   references.FPDF_DOCUMENT
	pages int
	form  bool
	stop  func() bool
	free  func()
}

// Ready waits until the reader is compiled, which the first call does. On a
// busy computer that takes seconds, which a document's own time should not
// pay for: call it before the context that bounds the document is made.
func Ready(ctx context.Context) error {
	_, err := ready(ctx)
	return err
}

func ready(ctx context.Context) (pdfium.Pool, error) {
	type started struct {
		pool pdfium.Pool
		err  error
	}
	done := make(chan started, 1)
	go func() {
		pool, err := start()
		done <- started{pool, err}
	}()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case s := <-done:
		if s.err != nil {
			return nil, fmt.Errorf("pdf: the PDF reader did not start: %w", s.err)
		}
		return s.pool, nil
	}
}

// Open reads the document in data. ctx bounds everything done with it: when
// it ends, whatever the document is in the middle of stops, and every later
// call returns ctx's error.
func Open(ctx context.Context, data []byte) (*Doc, error) {
	pool, err := ready(ctx)
	if err != nil {
		return nil, err
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case slots <- struct{}{}:
	}
	free := sync.OnceFunc(func() { <-slots })
	in, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		free()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("pdf: the PDF reader did not start: %w", err)
	}
	d := &Doc{ctx: ctx, in: in, free: free}
	d.stop = context.AfterFunc(ctx, func() { _ = in.Kill() })
	opened, err := in.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		err = d.failed(err)
		d.Close()
		return nil, err
	}
	d.doc = opened.Document
	count, err := in.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: d.doc})
	if err != nil {
		err = d.failed(err)
		d.Close()
		return nil, err
	}
	d.pages = count.PageCount
	if form, err := in.FPDF_GetFormType(&requests.FPDF_GetFormType{Document: d.doc}); err == nil {
		d.form = form.FormType != enums.FPDF_FORMTYPE_NONE
	}
	return d, nil
}

// failed says what a call's error means: the document's time is up, it asks
// for a password, or it is no PDF.
func (d *Doc) failed(err error) error {
	switch {
	case d.ctx.Err() != nil:
		return d.ctx.Err()
	case errors.Is(err, pdfiumerrors.ErrPassword), errors.Is(err, pdfiumerrors.ErrSecurity):
		return ErrPassword
	case errors.Is(err, pdfiumerrors.ErrFormat), errors.Is(err, pdfiumerrors.ErrFile), errors.Is(err, pdfiumerrors.ErrUnknown):
		return ErrDamaged
	}
	// What is left is the module's own: out of its memory, or a fault the
	// sandbox stopped. Its first line says which; the rest is a stack.
	first, _, _ := strings.Cut(err.Error(), "\n")
	return fmt.Errorf("pdf: this document could not be read: %s", first)
}

// Close lets the document go, and the memory it took.
func (d *Doc) Close() {
	// Kill, when ctx ended, has closed it already: a second close is an error
	// that says so.
	d.stop()
	_ = d.in.Close()
	d.free()
}

// Pages is how many pages the document says it has. It is the document's
// word: a hostile one says millions.
func (d *Doc) Pages() int { return d.pages }

// load opens page i (from 0). What a person typed into a form is not on the
// page until its fields are drawn into it, which is done in the copy in
// memory, so a filled-in form is read and shown with its answers.
func (d *Doc) load(i int) (references.FPDF_PAGE, error) {
	open := func() (references.FPDF_PAGE, error) {
		p, err := d.in.FPDF_LoadPage(&requests.FPDF_LoadPage{Document: d.doc, Index: i})
		if err != nil {
			return "", d.failed(err)
		}
		return p.Page, nil
	}
	page, err := open()
	if err != nil || !d.form {
		return page, err
	}
	_, err = d.in.FPDFPage_Flatten(&requests.FPDFPage_Flatten{Page: byRef(page), Usage: requests.FPDFPage_FlattenUsageNormalDisplay})
	if err != nil && d.ctx.Err() != nil {
		return "", d.ctx.Err()
	}
	d.unload(page)
	return open()
}

func (d *Doc) unload(page references.FPDF_PAGE) {
	_, _ = d.in.FPDF_ClosePage(&requests.FPDF_ClosePage{Page: page})
}

func byRef(page references.FPDF_PAGE) requests.Page {
	return requests.Page{ByReference: &page}
}

// Text returns page i (from 0) as text laid out as the page is: what stands
// side by side on it is side by side, so the columns of a table line up. A
// page with no text gives "", which is what a scan is.
func (d *Doc) Text(i int) (string, error) {
	page, err := d.load(i)
	if err != nil {
		return "", err
	}
	defer d.unload(page)
	// The characters are counted before they are read: reading them takes
	// memory of ours for each, which the module's own bound does not cover.
	text, err := d.in.FPDFText_LoadPage(&requests.FPDFText_LoadPage{Page: byRef(page)})
	if err != nil {
		return "", d.failed(err)
	}
	count, err := d.in.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: text.TextPage})
	_, _ = d.in.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: text.TextPage})
	if err != nil {
		return "", d.failed(err)
	}
	if count.Count > maxPageChars {
		return "", ErrDense
	}
	if count.Count <= 0 {
		return "", nil
	}
	chars, err := d.in.GetPageTextStructured(&requests.GetPageTextStructured{Page: byRef(page), Mode: requests.GetPageTextStructuredModeChars})
	if err != nil {
		return "", d.failed(err)
	}
	glyphs := make([]glyph, len(chars.Chars))
	for i, c := range chars.Chars {
		p := c.PointPosition
		glyphs[i] = glyph{text: c.Text, angle: c.Angle,
			left: min(p.Left, p.Right), right: max(p.Left, p.Right), bottom: min(p.Top, p.Bottom), top: max(p.Top, p.Bottom)}
	}
	return layout(glyphs), nil
}

// Image is a page drawn: a JPEG and its size.
type Image struct {
	JPEG          []byte
	Width, Height int
}

// Render draws page i (from 0) at most side pixels wide and high, with its
// annotations and what a form was filled in with. Nothing the page names is
// fetched: the module has no network, and a script in it is not run, since
// this PDFium is built without one.
func (d *Doc) Render(i, side int) (Image, error) {
	page, err := d.load(i)
	if err != nil {
		return Image{}, err
	}
	defer d.unload(page)
	out, err := d.in.RenderToFile(&requests.RenderToFile{
		RenderPageInPixels: &requests.RenderPageInPixels{Page: byRef(page), Width: side, Height: side, RenderFlags: enums.FPDF_RENDER_FLAG_ANNOT},
		OutputFormat:       requests.RenderToFileOutputFormatJPG,
		OutputTarget:       requests.RenderToFileOutputTargetBytes,
		OutputQuality:      jpegQuality,
	})
	if err != nil {
		return Image{}, d.failed(err)
	}
	if out.ImageBytes == nil {
		return Image{}, errors.New("pdf: the page drew nothing")
	}
	return Image{JPEG: *out.ImageBytes, Width: out.Width, Height: out.Height}, nil
}
