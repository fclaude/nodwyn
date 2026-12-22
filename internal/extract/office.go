package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	zpath "path"
	"sort"
	"strconv"
	"strings"
	"time"
)

// An Office file is a zip of XML parts. What a hostile one can do is unpack
// to far more than it is, by its compression or by naming one part or one
// string many times over; it cannot run anything, since a macro, a formula, a
// field and a link to somewhere else are text here or are not read at all.

// maxUnpacked bounds what an Office file may inflate to.
const maxUnpacked = 64 << 20

// officeTime bounds reading one: a file can name one large part thousands of
// times, with no text in it to reach the other bound.
const officeTime = 30 * time.Second

// readOffice reads the document in raw by its extension.
func readOffice(ctx context.Context, raw []byte, ext string) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	ctx = until{ctx, time.Now().Add(officeTime)}
	r, err := openZip(raw)
	if err != nil {
		return Result{}, err
	}
	out := &writer{}
	pages := 0
	switch ext {
	case ".docx":
		err = docx(ctx, r, out)
	case ".xlsx":
		pages, err = xlsx(ctx, r, out)
	case ".pptx":
		pages, err = pptx(ctx, r, out)
	}
	if err != nil && !errors.Is(err, errFull) {
		return Result{}, err
	}
	if out.full {
		out.b.WriteString(fmt.Sprintf("\n[the rest is not shown: the text before it is %d MB]\n", maxText>>20))
	}
	return Result{Type: strings.TrimPrefix(ext, "."), Text: strings.ToValidUTF8(out.b.String(), "\ufffd"), Pages: pages}, nil
}

// until is a context that also ends at a time. Its readers only ever ask it
// for Err, between two tokens, so it needs no timer.
type until struct {
	context.Context
	at time.Time
}

func (u until) Err() error {
	if err := u.Context.Err(); err != nil {
		return err
	}
	if time.Now().After(u.at) {
		return errOfficeTime
	}
	return nil
}

var errOfficeTime = fmt.Errorf("extract: this document took more than %d seconds to read, so it was stopped", int(officeTime.Seconds()))

// errFull stops a reader whose text has reached its bound.
var errFull = errors.New("extract: the text reached its bound")

// writer gathers a document's text, at most maxText of it.
type writer struct {
	b    strings.Builder
	full bool
}

func (w *writer) write(s string) {
	if w.full || w.b.Len()+len(s) > maxText {
		w.full = true
		return
	}
	w.b.WriteString(s)
}

// openZip opens an Office file and checks it cannot inflate past the bound.
func openZip(raw []byte) (*zip.Reader, error) {
	r, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		if bytes.HasPrefix(raw, []byte("\xd0\xcf\x11\xe0")) {
			// The container of old Office files, which a locked new one is
			// put in as well.
			return nil, unreadable{errors.New("this Office file asks for a password, or is of a format before 2007: save it again without one, in today's format")}
		}
		return nil, fmt.Errorf("extract: not a valid Office file: %w", err)
	}
	return r, unpackBound(r)
}

// unpackBound refuses a package whose parts inflate past maxUnpacked.
func unpackBound(r *zip.Reader) error {
	var total uint64
	for _, f := range r.File {
		// Each on its own first: two sizes near 2^64 add up to a small one.
		if total += min(f.UncompressedSize64, maxUnpacked+1); total > maxUnpacked {
			return fmt.Errorf("extract: the file unpacks to more than %d MB", maxUnpacked>>20)
		}
	}
	return nil
}

func readZip(r *zip.Reader, name string) ([]byte, error) {
	for _, f := range r.File {
		if f.Name == name {
			return readPart(f)
		}
	}
	return nil, os.ErrNotExist
}

// readPart reads a part, no more of it than the size it declares: that is
// what unpackBound added up.
func readPart(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	declared := int64(min(f.UncompressedSize64, maxUnpacked))
	raw, err := io.ReadAll(io.LimitReader(rc, declared+1))
	if err == nil && int64(len(raw)) > declared {
		err = fmt.Errorf("extract: %s unpacks to more than it says", f.Name)
	}
	return raw, err
}

// walkXML calls on for each start element, end element and character data,
// until it returns an error. It checks cancellation between tokens, so a
// large part does not keep parsing after the request for it has ended. The
// decoder resolves no entity but XML's own five, so a document cannot name a
// file or expand one into many.
func walkXML(ctx context.Context, raw []byte, on func(tok xml.Token) error) error {
	d := xml.NewDecoder(bytes.NewReader(raw))
	d.Strict = false
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := on(tok); err != nil {
			return err
		}
	}
}

// attr is the value of t's attribute with that local name, or "".
func attr(t xml.StartElement, local string) string {
	for _, a := range t.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// pptx reads each slide's text in the order of the deck, which
// presentation.xml gives and the numbers in the slides' file names do not
// once slides are moved, added or deleted.
func pptx(ctx context.Context, r *zip.Reader, out *writer) (int, error) {
	var slides []string
	parts, err := orderedParts(ctx, r, "ppt/presentation.xml", "ppt/_rels/presentation.xml.rels", "sldId")
	if err != nil {
		return 0, err
	}
	for _, p := range parts {
		slides = append(slides, p.path)
	}
	if len(slides) == 0 {
		slides = numbered(r, "ppt/slides/slide", ".xml")
	}
	for i, name := range slides {
		raw, err := readZip(r, name)
		if err != nil {
			continue
		}
		out.write(fmt.Sprintf("## Slide %d\n", i+1))
		inText := false
		err = walkXML(ctx, raw, func(tok xml.Token) error {
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "t" {
					inText = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "t":
					inText = false
				case "p":
					out.write("\n")
				}
			case xml.CharData:
				if inText {
					out.write(string(t))
				}
			}
			if out.full {
				return errFull
			}
			return nil
		})
		if err != nil {
			return len(slides), err
		}
		out.write("\n")
	}
	return len(slides), nil
}

// numbered lists zip entries prefix<N>suffix in numeric order.
func numbered(r *zip.Reader, prefix, suffix string) []string {
	type item struct {
		n    int
		name string
	}
	var items []item
	for _, f := range r.File {
		if strings.HasPrefix(f.Name, prefix) && strings.HasSuffix(f.Name, suffix) {
			if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(f.Name, prefix), suffix)); err == nil {
				items = append(items, item{n, f.Name})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].n < items[j].n })
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.name
	}
	return out
}

// part is a document part named by a package's main part: the label it gives
// (a sheet's name) and where it is in the zip.
type part struct{ name, path string }

// orderedParts lists, in the order main gives them, the parts its elem
// elements (sheet, sldId) refer to by relationship id, resolved through the
// relationships in rels. A package that does not say (no such parts) gives
// none, and the caller goes by the file names.
func orderedParts(ctx context.Context, r *zip.Reader, main, rels, elem string) ([]part, error) {
	targets := map[string]string{}
	if raw, err := readZip(r, rels); err == nil {
		base := zpath.Dir(zpath.Dir(rels)) // the folder the relationships are relative to
		err = walkXML(ctx, raw, func(tok xml.Token) error {
			t, ok := tok.(xml.StartElement)
			if !ok || t.Name.Local != "Relationship" {
				return nil
			}
			var id, target string
			external := false
			for _, a := range t.Attr {
				switch a.Name.Local {
				case "Id":
					id = a.Value
				case "Target":
					target = a.Value
				case "TargetMode":
					external = a.Value == "External"
				}
			}
			if id == "" || target == "" || external {
				return nil
			}
			if rest, ok := strings.CutPrefix(target, "/"); ok {
				targets[id] = rest
			} else {
				targets[id] = zpath.Join(base, target)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	raw, err := readZip(r, main)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []part
	err = walkXML(ctx, raw, func(tok xml.Token) error {
		t, ok := tok.(xml.StartElement)
		if !ok || t.Name.Local != elem {
			return nil
		}
		var p part
		for _, a := range t.Attr {
			switch {
			case a.Name.Local == "name":
				p.name = a.Value
			case a.Name.Local == "id" && a.Name.Space != "": // r:id, not the slide's own id
				p.path = targets[a.Value]
			}
		}
		if p.path != "" {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}
