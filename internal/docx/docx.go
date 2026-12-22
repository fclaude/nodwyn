// Package docx writes Word documents from Markdown, in Go (ADR 70 §3).
//
// It parses with goldmark and writes the parts of a .docx itself: headings,
// paragraphs with bold, italic, struck, code and links, lists, tables,
// quotes, code, footnotes, images and rules. The styles are the ones a
// person finds in Word under their own names, so a document can be restyled
// there.
//
// The source may come from anywhere, so nothing in it reaches the document
// but as text or as one of those: HTML and other markup written into it is
// text, a link is one only to a web page or a mail address and is followed
// only by a person's click, and the document holds no field, macro or
// reference that a program would fetch when it opens the file. An image is
// embedded from the bytes the caller gives for it, or left out.
package docx

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	markdownhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const (
	// MaxSource is the longest Markdown converted, some four hundred pages.
	// The parser cannot be stopped, and the worst source found for it (link
	// definitions and nothing else) takes 9 s at this size and four times
	// that at twice it.
	MaxSource = 1 << 20
	// maxDepth is how deep lists, quotes and emphasis may nest. Word numbers
	// nine levels; a line of a million ">" would take the stack.
	maxDepth = 100
	// maxImages bounds what the images add up to.
	maxImages = 48 << 20

	// The page is A4 with margins of an inch, in twentieths of a point.
	pageWidth, pageHeight, margin = 11906, 16838, 1440
	textWidth                     = pageWidth - 2*margin
	// An image is drawn at 96 dots to the inch, in English Metric Units,
	// and no larger than the text.
	emuPerPixel = 9525
	emuPerTwip  = 635
)

// Image is a picture to embed: its bytes and what they are.
type Image struct {
	Data          []byte
	Format        string // "PNG", "JPEG" or "GIF"
	Width, Height int    // pixels
}

// Result is a document and what was not carried into it as written.
type Result struct {
	Document []byte
	// Dropped names each image left out, with why; its description is kept.
	Dropped []string
	// Raw reports markup in the source that is shown as text.
	Raw bool
}

// FromMarkdown converts source. image gives the picture an image names, or
// why it is left out.
func FromMarkdown(source []byte, image func(name string) (Image, string)) (Result, error) {
	if len(source) > MaxSource {
		return Result{}, fmt.Errorf("the document is %d KB; at most %d KB are converted: split it", len(source)>>10, MaxSource>>10)
	}
	source = bytes.ReplaceAll(bytes.TrimPrefix(source, []byte("\xef\xbb\xbf")), []byte("\r\n"), []byte("\n"))
	for i, line := range bytes.Split(source, []byte("\n")) {
		if markers(line) > maxDepth {
			return Result{}, fmt.Errorf("line %d nests lists or quotes more than %d deep", i+1, maxDepth)
		}
	}
	front, source := frontMatter(source)
	md := goldmark.New(
		goldmark.WithExtensions(extension.Table, extension.Strikethrough, extension.TaskList, extension.Footnote, extension.Linkify),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
	)
	root := md.Parser().Parse(text.NewReader(source))
	w := &writer{source: source, image: image, bookmarks: map[string]int{}, notes: map[int]ast.Node{}}
	w.collect(root)
	if front["title"] != "" {
		w.paragraph(`<w:pStyle w:val="Title"/>`, run("", front["title"]))
	}
	for _, k := range []string{"author", "date"} {
		if front[k] != "" {
			w.paragraph(`<w:pStyle w:val="Subtitle"/>`, run("", front[k]))
		}
	}
	w.blocks(root, place{})
	if w.err != nil {
		return Result{}, w.err
	}
	document, err := w.pack(front["title"], front["author"])
	if err != nil {
		return Result{}, err
	}
	return Result{Document: document, Dropped: w.dropped, Raw: w.raw}, nil
}

var marker = regexp.MustCompile(`^[ \t]*(?:>|(?:[-+*]|[0-9]{1,9}[.)])(?:[ \t]|$))`)

// markers counts the quotes and list items a line opens, up to one more than
// is allowed. A rule (- - -) opens none.
func markers(line []byte) int {
	bare := bytes.ReplaceAll(bytes.ReplaceAll(line, []byte(" "), nil), []byte("\t"), nil)
	if len(bytes.Trim(bare, "-")) == 0 || len(bytes.Trim(bare, "*")) == 0 {
		return 0
	}
	n := 0
	for n <= maxDepth {
		at := marker.FindIndex(line)
		if at == nil {
			break
		}
		line = line[at[1]:]
		n++
	}
	return n
}

var frontLine = regexp.MustCompile(`^(title|author|date):[ \t]*(.*?)[ \t]*$`)

// frontMatter takes the block of settings some Markdown begins with, between
// two lines of dashes, and the title, author and date it names. It is not
// parsed as YAML: a value that is not on its key's line is left out.
func frontMatter(source []byte) (map[string]string, []byte) {
	out := map[string]string{}
	rest, ok := bytes.CutPrefix(source, []byte("---\n"))
	if !ok {
		return out, source
	}
	block, after, ok := bytes.Cut(rest, []byte("\n---\n"))
	if !ok {
		if block, ok = bytes.CutSuffix(rest, []byte("\n---")); !ok {
			return out, source
		}
		after = nil
	}
	first, _, _ := bytes.Cut(block, []byte("\n"))
	if !bytes.Contains(first, []byte(":")) {
		return out, source // a rule, and text between it and the next
	}
	for _, line := range strings.Split(string(block), "\n") {
		if m := frontLine.FindStringSubmatch(line); m != nil {
			value := m[2]
			if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
				value = value[1 : len(value)-1]
			}
			out[m[1]] = value
		}
	}
	return out, after
}

// place is where a block stands: in a list, at a level, in a quote, in a
// table's cell.
type place struct {
	depth  int
	list   int // the list's number, 0 for none
	level  int // the list's level, from 0
	first  bool
	quote  bool
	indent int // in twentieths of a point
	width  int // of a cell; 0 is the text's
}

type writer struct {
	source  []byte
	image   func(string) (Image, string)
	body    strings.Builder
	links   []string // what each hyperlink points at, by its relationship
	images  []Image
	names   map[string]int // an image already embedded, by the name it was given
	size    int
	numbers []numbered // each numbered list; the first is list 2
	notes   map[int]ast.Node
	used    []int // the footnotes, in the order the text refers to them
	// bookmarks are the headings a link in the document can go to, by the id
	// Markdown gives them.
	bookmarks map[string]int
	drawings  int
	dropped   []string
	raw       bool
	err       error
}

// collect finds what a link or a note may refer to before it is met.
func (w *writer) collect(root ast.Node) {
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		if list, ok := n.(*extast.FootnoteList); ok {
			for f := list.FirstChild(); f != nil; f = f.NextSibling() {
				if note, ok := f.(*extast.Footnote); ok {
					w.notes[note.Index] = note
				}
			}
		}
		if h, ok := n.(*ast.Heading); ok {
			if id, ok := h.AttributeString("id"); ok {
				if b, ok := id.([]byte); ok {
					w.bookmarks[string(b)] = len(w.bookmarks) + 1
				}
			}
		}
	}
}

func (w *writer) fail(format string, args ...any) {
	if w.err == nil {
		w.err = fmt.Errorf(format, args...)
	}
}

// deeper is p one level further in, and false when that is too deep.
func (w *writer) deeper(p place) (place, bool) {
	p.depth++
	if p.depth > maxDepth {
		w.fail("the document nests more than %d deep", maxDepth)
		return p, false
	}
	return p, w.err == nil
}

func (w *writer) paragraph(props, content string) {
	w.body.WriteString("<w:p>")
	if props != "" {
		w.body.WriteString("<w:pPr>" + props + "</w:pPr>")
	}
	w.body.WriteString(content + "</w:p>")
}

// props are a paragraph's properties at p, in the order the schema has them:
// style, list, border, spacing, indentation, alignment.
func (p place) props(style string) string {
	var b strings.Builder
	switch {
	case style != "":
	case p.list > 0:
		style = "ListParagraph"
	case p.quote:
		style = "Quote"
	case p.width > 0:
		style = "TableText"
	}
	if style != "" {
		b.WriteString(`<w:pStyle w:val="` + style + `"/>`)
	}
	if p.list > 0 && p.first {
		fmt.Fprintf(&b, `<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, min(p.level, 8), p.list)
		if p.indent != listIndent(p.level) { // the list is in a quote
			fmt.Fprintf(&b, `<w:ind w:left="%d" w:hanging="%d"/>`, p.indent, hanging)
		}
	} else if p.indent > 0 {
		fmt.Fprintf(&b, `<w:ind w:left="%d"/>`, p.indent)
	}
	return b.String()
}

const step = 360 // how far each level of a list or a quote goes in

func (w *writer) blocks(parent ast.Node, p place) {
	p, ok := w.deeper(p)
	if !ok {
		return
	}
	first := p.first
	for n := parent.FirstChild(); n != nil && w.err == nil; n = n.NextSibling() {
		p.first = first
		w.block(n, p)
		first = false
	}
}

func (w *writer) block(n ast.Node, p place) {
	switch n := n.(type) {
	case *ast.Heading:
		content := w.inlines(n, format{}, p)
		if id, ok := n.AttributeString("id"); ok {
			if b, ok := id.([]byte); ok {
				if at := w.bookmarks[string(b)]; at > 0 {
					content = fmt.Sprintf(`<w:bookmarkStart w:id="%d" w:name="h%d"/>%s<w:bookmarkEnd w:id="%d"/>`, at, at, content, at)
				}
			}
		}
		if p.width > 0 || p.list > 0 {
			w.paragraph(p.props(""), content)
			return
		}
		w.paragraph(fmt.Sprintf(`<w:pStyle w:val="Heading%d"/>`, n.Level), content)
	case *ast.Paragraph, *ast.TextBlock:
		w.paragraph(p.props(""), w.inlines(n, format{}, p))
	case *ast.ThematicBreak:
		w.paragraph(`<w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="A6A6A6"/></w:pBdr>`, "")
	case *ast.Blockquote:
		p.quote, p.indent, p.first = true, p.indent+step, false
		w.blocks(n, p)
	case *ast.List:
		w.list(n, p)
	case *ast.CodeBlock:
		w.code(n, p)
	case *ast.FencedCodeBlock:
		w.code(n, p)
	case *ast.HTMLBlock:
		var b strings.Builder
		for i := range n.Lines().Len() {
			line := n.Lines().At(i)
			b.Write(line.Value(w.source))
		}
		if n.HasClosure() {
			b.Write(n.ClosureLine.Value(w.source))
		}
		if s := strings.TrimSpace(b.String()); s != "" && !comment(s) {
			w.raw = true
			w.codeText(strings.TrimRight(b.String(), "\n"), p)
		}
	case *extast.Table:
		w.table(n, p)
	case *extast.FootnoteList:
		// Each is written where the document's notes are.
	default:
		if n.Type() == ast.TypeBlock {
			w.blocks(n, p)
		}
	}
}

// comment reports whether HTML is only a comment, which Markdown writers use
// for notes to themselves.
func comment(s string) bool {
	return strings.HasPrefix(s, "<!--") && strings.Index(s, "-->") == len(s)-3
}

func (w *writer) list(n *ast.List, p place) {
	inner := p
	if p.list > 0 {
		inner.level++
	}
	inner.list, inner.indent = 1, p.indent+2*step
	if n.IsOrdered() {
		w.numbers = append(w.numbers, numbered{n.Start, inner.level})
		inner.list = len(w.numbers) + 1
	}
	for item := n.FirstChild(); item != nil && w.err == nil; item = item.NextSibling() {
		inner.first = true
		if item.ChildCount() == 0 {
			w.paragraph(inner.props(""), "")
			continue
		}
		w.blocks(item, inner)
	}
}

func (w *writer) code(n ast.Node, p place) {
	var b strings.Builder
	for i := range n.Lines().Len() {
		line := n.Lines().At(i)
		b.Write(line.Value(w.source))
	}
	w.codeText(strings.TrimSuffix(b.String(), "\n"), p)
}

// codeText is one paragraph, its lines broken, so that Word shades them as
// one block and keeps them as one when a person edits them.
func (w *writer) codeText(s string, p place) {
	p.first = false
	w.paragraph(p.props("SourceCode"), run("", s))
}

func (w *writer) table(n *extast.Table, p place) {
	columns := len(n.Alignments)
	if columns == 0 {
		return
	}
	width := textWidth - p.indent
	if p.width > 0 {
		width = p.width
	}
	each := max(width/columns, 200)
	w.body.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/>`)
	fmt.Fprintf(&w.body, `<w:tblW w:w="%d" w:type="dxa"/>`, each*columns)
	if p.indent > 0 {
		fmt.Fprintf(&w.body, `<w:tblInd w:w="%d" w:type="dxa"/>`, p.indent)
	}
	w.body.WriteString(`<w:tblLook w:val="0420" w:firstRow="1" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="0" w:noVBand="1"/></w:tblPr><w:tblGrid>`)
	for range columns {
		fmt.Fprintf(&w.body, `<w:gridCol w:w="%d"/>`, each)
	}
	w.body.WriteString("</w:tblGrid>")
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		_, head := row.(*extast.TableHeader)
		w.body.WriteString("<w:tr>")
		if head {
			// Repeated at the top of each page a long table goes over.
			w.body.WriteString("<w:trPr><w:cantSplit/><w:tblHeader/></w:trPr>")
		}
		cell := row.FirstChild()
		for i := range columns {
			fmt.Fprintf(&w.body, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, each)
			if head {
				w.body.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/>`)
			}
			w.body.WriteString("</w:tcPr>")
			props := `<w:pStyle w:val="TableText"/>`
			switch n.Alignments[i] {
			case extast.AlignRight:
				props += `<w:jc w:val="right"/>`
			case extast.AlignCenter:
				props += `<w:jc w:val="center"/>`
			}
			content := ""
			if cell != nil {
				content = w.inlines(cell, format{bold: head}, place{depth: p.depth, width: each})
				cell = cell.NextSibling()
			}
			w.paragraph(props, content)
			w.body.WriteString("</w:tc>")
		}
		w.body.WriteString("</w:tr>")
	}
	// Two tables with nothing between them are one to Word, and a table is
	// not the last thing in a document.
	w.body.WriteString(`</w:tbl>`)
	w.paragraph(`<w:spacing w:before="0" w:after="0"/>`, "")
}

// format is how a stretch of text is written.
type format struct {
	bold, italic, struck, code, link bool
}

// props are its properties, in the order the schema has them.
func (f format) props() string {
	var b strings.Builder
	switch {
	case f.code:
		b.WriteString(`<w:rStyle w:val="CodeCharacter"/>`)
	case f.link:
		b.WriteString(`<w:rStyle w:val="Hyperlink"/>`)
	}
	if f.bold {
		b.WriteString("<w:b/>")
	}
	if f.italic {
		b.WriteString("<w:i/>")
	}
	if f.struck {
		b.WriteString("<w:strike/>")
	}
	return b.String()
}

// run is text with its properties, its line ends and tabs as Word has them.
func run(props, s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.WriteString("<w:r>")
	if props != "" {
		b.WriteString("<w:rPr>" + props + "</w:rPr>")
	}
	for i, line := range strings.Split(s, "\n") {
		if i > 0 {
			b.WriteString("<w:br/>")
		}
		for j, part := range strings.Split(line, "\t") {
			if j > 0 {
				b.WriteString("<w:tab/>")
			}
			if part != "" {
				b.WriteString(`<w:t xml:space="preserve">` + escape(part) + `</w:t>`)
			}
		}
	}
	b.WriteString("</w:r>")
	return b.String()
}

// escape is s as XML text or an attribute's value. What XML has no character
// for, a control character or a half of a pair, becomes U+FFFD.
func escape(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s)) // a bytes.Buffer never fails
	return b.String()
}

var lineBreak = regexp.MustCompile(`(?i)^<br\s*/?>$`)

func (w *writer) inlines(parent ast.Node, f format, p place) string {
	p, ok := w.deeper(p)
	if !ok {
		return ""
	}
	var b strings.Builder
	for n := parent.FirstChild(); n != nil && w.err == nil; n = n.NextSibling() {
		switch n := n.(type) {
		case *ast.Text:
			s := unescape(n, w.source)
			switch {
			case n.HardLineBreak():
				s = strings.TrimRight(s, " ") + "\n"
			case n.SoftLineBreak():
				s += " "
			}
			b.WriteString(run(f.props(), s))
		case *ast.String:
			b.WriteString(run(f.props(), string(n.Value)))
		case *ast.CodeSpan:
			g := f
			g.code = true
			var s strings.Builder
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					s.Write(t.Segment.Value(w.source))
				}
			}
			b.WriteString(run(g.props(), strings.ReplaceAll(s.String(), "\n", " ")))
		case *ast.Emphasis:
			g := f
			if n.Level >= 2 {
				g.bold = true
			} else {
				g.italic = true
			}
			b.WriteString(w.inlines(n, g, p))
		case *extast.Strikethrough:
			g := f
			g.struck = true
			b.WriteString(w.inlines(n, g, p))
		case *ast.Link:
			b.WriteString(w.link(string(util.URLEscape(n.Destination, true)), f, func(g format) string { return w.inlines(n, g, p) }))
		case *ast.AutoLink:
			to := string(n.URL(w.source))
			if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(to), "mailto:") {
				to = "mailto:" + to
			}
			b.WriteString(w.link(to, f, func(g format) string { return run(g.props(), string(n.Label(w.source))) }))
		case *ast.Image:
			b.WriteString(w.picture(n, f, p))
		case *ast.RawHTML:
			var s strings.Builder
			for i := range n.Segments.Len() {
				seg := n.Segments.At(i)
				s.Write(seg.Value(w.source))
			}
			switch markup := s.String(); {
			case lineBreak.MatchString(markup):
				b.WriteString("<w:r><w:br/></w:r>")
			case comment(markup):
			default:
				w.raw = true
				g := f
				g.code = true
				b.WriteString(run(g.props(), markup))
			}
		case *extast.TaskCheckBox:
			box := "\u2610 "
			if n.IsChecked {
				box = "\u2612 "
			}
			b.WriteString(run(f.props(), box))
		case *extast.FootnoteLink:
			b.WriteString(w.note(n.Index))
		case *extast.FootnoteBacklink:
			// Word goes back from a note by itself.
		default:
			b.WriteString(w.inlines(n, f, p))
		}
	}
	return b.String()
}

// link writes what is linked, as a link when it goes to a web page, a mail
// address or a heading of this document. Any other (a file, a script, a
// share on a network, which Windows signs in to) is its text alone.
func (w *writer) link(to string, f format, content func(format) string) string {
	if id, ok := strings.CutPrefix(to, "#"); ok {
		if name, err := url.PathUnescape(id); err == nil {
			id = name
		}
		if at := w.bookmarks[id]; at > 0 {
			f.link = true
			return fmt.Sprintf(`<w:hyperlink w:anchor="h%d" w:history="1">%s</w:hyperlink>`, at, content(f))
		}
		return content(f)
	}
	u, err := url.Parse(to)
	if err != nil {
		return content(f)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return content(f)
		}
	case "mailto":
	default:
		return content(f)
	}
	w.links = append(w.links, u.String())
	f.link = true
	return fmt.Sprintf(`<w:hyperlink r:id="rLink%d" w:history="1">%s</w:hyperlink>`, len(w.links), content(f))
}

// picture embeds an image, or keeps its description.
func (w *writer) picture(n *ast.Image, f format, p place) string {
	about := plain(n, w.source, 0)
	to := string(util.UnescapePunctuations(util.ResolveEntityNames(util.ResolveNumericReferences(n.Destination))))
	at, known := w.names[to]
	if !known {
		img, why := w.image(to)
		if why == "" && (len(img.Data) == 0 || img.Width <= 0 || img.Height <= 0) {
			why = "not a picture"
		}
		if why == "" && w.size+len(img.Data) > maxImages {
			why = fmt.Sprintf("the images before it are %d MB", w.size>>20)
		}
		if why != "" {
			if len(to) > 200 {
				to = to[:200] + "…"
			}
			w.dropped = append(w.dropped, strings.ToValidUTF8(to, "\ufffd")+" ("+why+")")
			return run(f.props(), about)
		}
		w.images = append(w.images, img)
		w.size += len(img.Data)
		at = len(w.images)
		if w.names == nil {
			w.names = map[string]int{}
		}
		w.names[to] = at
	}
	img := w.images[at-1]
	room := textWidth - p.indent
	if p.width > 0 {
		room = p.width - 220
	}
	cx, cy := img.Width*emuPerPixel, img.Height*emuPerPixel
	if most := max(room, 400) * emuPerTwip; cx > most {
		cx, cy = most, max(1, int(float64(cy)*float64(most)/float64(cx)))
	}
	if most := (pageHeight - 2*margin - 600) * emuPerTwip; cy > most {
		cx, cy = max(1, int(float64(cx)*float64(most)/float64(cy))), most
	}
	w.drawings++
	return fmt.Sprintf(`<w:r><w:drawing><wp:inline distT="0" distB="0" distL="0" distR="0"><wp:extent cx="%[1]d" cy="%[2]d"/><wp:docPr id="%[3]d" name="Picture %[3]d" descr="%[4]s"/>`+
		`<wp:cNvGraphicFramePr><a:graphicFrameLocks xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" noChangeAspect="1"/></wp:cNvGraphicFramePr>`+
		`<a:graphic xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><a:graphicData uri="http://schemas.openxmlformats.org/drawingml/2006/picture">`+
		`<pic:pic xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"><pic:nvPicPr><pic:cNvPr id="%[3]d" name="image%[5]d"/><pic:cNvPicPr/></pic:nvPicPr>`+
		`<pic:blipFill><a:blip r:embed="rImage%[5]d"/><a:stretch><a:fillRect/></a:stretch></pic:blipFill>`+
		`<pic:spPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="%[1]d" cy="%[2]d"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></pic:spPr></pic:pic>`+
		`</a:graphicData></a:graphic></wp:inline></w:drawing></w:r>`, cx, cy, w.drawings, escape(about), at)
}

// unescape is a text node's characters, with Markdown's escapes and HTML's
// entities resolved, as its HTML writer would show them.
func unescape(n *ast.Text, source []byte) string {
	if n.IsRaw() {
		return string(n.Segment.Value(source))
	}
	return resolve(n.Segment.Value(source))
}

// resolve leaves the rules of Markdown's escapes and entities to its own
// writer of HTML, and undoes that writer's escaping.
func resolve(raw []byte) string {
	var b bytes.Buffer
	buffered := bufio.NewWriter(&b)
	markdownhtml.DefaultWriter.Write(buffered, raw)
	_ = buffered.Flush() // into a bytes.Buffer
	return html.UnescapeString(b.String())
}

// plain is a node's text without its formatting.
func plain(n ast.Node, source []byte, depth int) string {
	if depth > maxDepth {
		return ""
	}
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			b.WriteString(unescape(t, source))
			if t.SoftLineBreak() || t.HardLineBreak() {
				b.WriteByte(' ')
			}
			continue
		}
		b.WriteString(plain(c, source, depth+1))
	}
	return b.String()
}

// note refers to a footnote, whose text goes in the notes' own part.
func (w *writer) note(index int) string {
	if w.notes[index] == nil {
		return ""
	}
	w.used = append(w.used, index)
	return fmt.Sprintf(`<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteReference w:id="%d"/></w:r>`, len(w.used))
}

// pack writes the parts and zips them.
func (w *writer) pack(title, author string) ([]byte, error) {
	body := w.body.String()
	// The notes are written as the text is, into a part of their own. One
	// inside a note is not a note in Word.
	var notes strings.Builder
	for i := 0; i < len(w.used); i++ {
		index := w.used[i]
		w.body.Reset()
		fmt.Fprintf(&notes, `<w:footnote w:id="%d">`, i+1)
		seen := len(w.used)
		w.blocks(w.notes[index], place{depth: 1, width: textWidth})
		if w.err != nil {
			return nil, w.err
		}
		w.used = w.used[:seen]
		text := w.body.String()
		if text == "" {
			text = "<w:p></w:p>"
		}
		mark := `<w:r><w:rPr><w:rStyle w:val="FootnoteReference"/></w:rPr><w:footnoteRef/></w:r>` + run("", " ")
		text = strings.ReplaceAll(text, `<w:pStyle w:val="TableText"/>`, `<w:pStyle w:val="FootnoteText"/>`)
		if at := strings.Index(text, "</w:pPr>"); at >= 0 && at < strings.Index(text, "</w:p>") {
			text = text[:at+len("</w:pPr>")] + mark + text[at+len("</w:pPr>"):]
		}
		notes.WriteString(text + "</w:footnote>")
	}

	const relationship = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	var rels strings.Builder
	rel := func(id, kind, target string, external bool) {
		mode := ""
		if external {
			mode = ` TargetMode="External"`
		}
		fmt.Fprintf(&rels, `<Relationship Id="%s" Type="%s/%s" Target="%s"%s/>`, id, relationship, kind, escape(target), mode)
	}
	rel("rStyles", "styles", "styles.xml", false)
	rel("rNumbering", "numbering", "numbering.xml", false)
	rel("rSettings", "settings", "settings.xml", false)
	rel("rFootnotes", "footnotes", "footnotes.xml", false)
	shared := rels.String()
	rels.Reset()
	for i, to := range w.links {
		rel(fmt.Sprintf("rLink%d", i+1), "hyperlink", to, true)
	}
	for i, img := range w.images {
		rel(fmt.Sprintf("rImage%d", i+1), "image", mediaName(i, img), false)
	}
	own := rels.String()

	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	core := `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`
	if title != "" {
		core += "<dc:title>" + escape(title) + "</dc:title>"
	}
	if author != "" {
		core += "<dc:creator>" + escape(author) + "</dc:creator>"
	}
	core += `<dcterms:created xsi:type="dcterms:W3CDTF">` + now + `</dcterms:created></cp:coreProperties>`

	var out bytes.Buffer
	z := zip.NewWriter(&out)
	var errs []error
	part := func(name string, data []byte, store bool) {
		method := zip.Deflate
		if store {
			method = zip.Store // a picture is compressed already
		}
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err == nil {
			_, err = f.Write(data)
		}
		errs = append(errs, err)
	}
	const head = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	const spaces = ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="` + relationship + `" xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"`
	const relationships = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
	part("[Content_Types].xml", []byte(head+contentTypes), false)
	part("_rels/.rels", []byte(head+relationships+
		`<Relationship Id="rDocument" Type="`+relationship+`/officeDocument" Target="word/document.xml"/>`+
		`<Relationship Id="rCore" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`), false)
	part("docProps/core.xml", []byte(head+core), false)
	part("word/document.xml", []byte(head+"<w:document"+spaces+"><w:body>"+body+
		fmt.Sprintf(`<w:sectPr><w:pgSz w:w="%d" w:h="%d"/><w:pgMar w:top="%[3]d" w:right="%[3]d" w:bottom="%[3]d" w:left="%[3]d" w:header="708" w:footer="708" w:gutter="0"/></w:sectPr>`, pageWidth, pageHeight, margin)+
		"</w:body></w:document>"), false)
	part("word/_rels/document.xml.rels", []byte(head+relationships+shared+own+"</Relationships>"), false)
	part("word/_rels/footnotes.xml.rels", []byte(head+relationships+own+"</Relationships>"), false)
	part("word/styles.xml", []byte(head+styles), false)
	part("word/numbering.xml", []byte(head+numbering(w.numbers)), false)
	part("word/settings.xml", []byte(head+settings), false)
	part("word/footnotes.xml", []byte(head+"<w:footnotes"+spaces+">"+
		`<w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote>`+
		`<w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>`+
		notes.String()+"</w:footnotes>"), false)
	for i, img := range w.images {
		part("word/"+mediaName(i, img), img.Data, true)
	}
	errs = append(errs, z.Close())
	return out.Bytes(), errors.Join(errs...)
}

func mediaName(i int, img Image) string {
	return "media/image" + strconv.Itoa(i+1) + "." + strings.ToLower(img.Format)
}
