package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

func zipFile(t *testing.T, name string, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for n, body := range files {
		f, _ := w.Create(n)
		f.Write([]byte(body))
	}
	w.Close()
	path := filepath.Join(t.TempDir(), name)
	os.WriteFile(path, buf.Bytes(), 0o644)
	return path
}

func TestText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.md")
	os.WriteFile(path, []byte("\xef\xbb\xbf# Notes\nhello\n"), 0o644)
	r, err := File(context.Background(), path, "notes.md")
	if err != nil || r.Type != "text" || r.Text != "# Notes\nhello\n" {
		t.Fatalf("%+v %v", r, err)
	}
	os.WriteFile(path, []byte{0xff, 0xfe, 0}, 0o644)
	if _, err := File(context.Background(), path, "notes.txt"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("binary as text: %v", err)
	}
	if _, err := File(context.Background(), path, "photo.jpg"); !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), "sent as an image") {
		t.Fatalf("image: %v", err)
	}
	if _, err := File(context.Background(), path, "tool.exe"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("exe: %v", err)
	}
}

func TestDocx(t *testing.T) {
	path := zipFile(t, "letter.docx", map[string]string{"word/document.xml": `<?xml version="1.0"?>
<w:document xmlns:w="w"><w:body><w:p><w:r><w:t>Dear </w:t></w:r><w:r><w:t xml:space="preserve">family,</w:t></w:r></w:p><w:p><w:r><w:t>Line</w:t><w:tab/><w:t>two</w:t></w:r></w:p></w:body></w:document>`})
	r, err := File(context.Background(), path, "letter.docx")
	if err != nil || r.Text != "Dear family,\nLine\ttwo\n" {
		t.Fatalf("%q %v", r.Text, err)
	}
}

func TestXlsx(t *testing.T) {
	path := zipFile(t, "receipts.xlsx", map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="r"><sheets><sheet name="September" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="rId1" Target="worksheets/sheet1.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>Store</t></si><si><t>Amount</t></si><si><r><t>Corner </t></r><r><t>shop</t></r></si></sst>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row><c t="s"><v>0</v></c><c t="s"><v>1</v></c></row><row><c t="s"><v>2</v></c><c><v>12.5</v></c><c t="inlineStr"><is><t>paid</t></is></c></row></sheetData></worksheet>`,
	})
	r, err := File(context.Background(), path, "receipts.xlsx")
	want := "## September\n1: Store\tAmount\n2: Corner shop\t12.5\tpaid\n\n"
	if err != nil || r.Text != want || r.Pages != 1 {
		t.Fatalf("%q %v", r.Text, err)
	}
}

// A spreadsheet does not store empty cells or rows, so a cell is placed by
// its reference: the blank column under Notes stays blank, and the row that
// was never stored is a gap in the numbers. Sheets come in the workbook's
// order under its names, whichever files hold them.
func TestXlsxPlacesCellsByReferenceAndSheetsByTheWorkbook(t *testing.T) {
	path := zipFile(t, "book.xlsx", map[string]string{
		"xl/workbook.xml": `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` +
			`<sheet name="Summary" sheetId="2" r:id="rId2"/><sheet name="Data" sheetId="1" r:id="rId1"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships>` +
			`<Relationship Id="rId1" Type="x/worksheet" Target="worksheets/sheet1.xml"/>` +
			`<Relationship Id="rId2" Type="x/worksheet" Target="/xl/worksheets/sheet2.xml"/></Relationships>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData>` +
			`<row r="1"><c r="A1" t="inlineStr"><is><t>name</t></is></c><c r="B1" t="inlineStr"><is><t>notes</t></is></c><c r="C1" t="inlineStr"><is><t>total</t></is></c></row>` +
			`<row r="3"><c r="A3" t="inlineStr"><is><t>x</t></is></c><c r="C3"><v>5</v></c></row>` +
			`<row r="4"><c r="A4"/></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml": `<worksheet><sheetData><row r="2"><c r="B2"><v>7</v></c></row></sheetData></worksheet>`,
	})
	r, err := File(context.Background(), path, "book.xlsx")
	want := "## Summary\n2: \t7\n\n## Data\n1: name\tnotes\ttotal\n3: x\t\t5\n\n"
	if err != nil || r.Text != want || r.Pages != 2 {
		t.Fatalf("got %q, want %q (%v)", r.Text, want, err)
	}
}

// Slides are in the deck's order, numbered by it, whatever their files are
// called.
func TestPptxFollowsThePresentationsOrder(t *testing.T) {
	path := zipFile(t, "deck.pptx", map[string]string{
		"ppt/presentation.xml": `<p:presentation xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><p:sldIdLst>` +
			`<p:sldId id="258" r:id="rId3"/><p:sldId id="256" r:id="rId2"/></p:sldIdLst></p:presentation>`,
		"ppt/_rels/presentation.xml.rels": `<Relationships><Relationship Id="rId2" Target="slides/slide1.xml"/><Relationship Id="rId3" Target="slides/slide3.xml"/></Relationships>`,
		"ppt/slides/slide1.xml":           `<p:sld><a:p><a:r><a:t>Was first</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide3.xml":           `<p:sld><a:p><a:r><a:t>Was third</a:t></a:r></a:p></p:sld>`,
	})
	r, err := File(context.Background(), path, "deck.pptx")
	if err != nil || r.Pages != 2 || !strings.HasPrefix(r.Text, "## Slide 1\nWas third") || !strings.Contains(r.Text, "## Slide 2\nWas first") {
		t.Fatalf("%q %v", r.Text, err)
	}
}

func TestPptx(t *testing.T) {
	path := zipFile(t, "deck.pptx", map[string]string{
		"ppt/slides/slide10.xml": `<p:sld><a:p><a:r><a:t>Last</a:t></a:r></a:p></p:sld>`,
		"ppt/slides/slide2.xml":  `<p:sld><a:p><a:r><a:t>Second</a:t></a:r></a:p></p:sld>`,
	})
	r, err := File(context.Background(), path, "deck.pptx")
	if err != nil || r.Pages != 2 || !strings.Contains(r.Text, "## Slide 1\nSecond") || !strings.Contains(r.Text, "## Slide 2\nLast") {
		t.Fatalf("%q %v", r.Text, err)
	}
}

func TestZipBombRefused(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, _ := w.Create("word/document.xml")
	f.Write(bytes.Repeat([]byte("a"), maxUnpacked+1))
	w.Close()
	path := filepath.Join(t.TempDir(), "bomb.docx")
	os.WriteFile(path, buf.Bytes(), 0o644)
	if _, err := File(context.Background(), path, "bomb.docx"); err == nil {
		t.Fatal("inflated past the bound")
	}
}

// A PDF is read with nothing installed, each page under its number.
func TestPDF(t *testing.T) {
	t.Setenv("PATH", "")
	path := filepath.Join(t.TempDir(), "roadmap.pdf")
	must.WriteFile(t, path, document.PDF(document.Lines("Roadmap Q4"), nil, document.Lines("Appendix")), 0o644)
	r, err := File(context.Background(), path, "roadmap.pdf")
	want := "## Page 1\nRoadmap Q4\n\n## Page 2\n[no text on this page: a picture, or a scan]\n\n## Page 3\nAppendix\n\n"
	if err != nil || r.Type != "pdf" || r.Pages != 3 || r.Text != want {
		t.Fatalf("%+v %v", r, err)
	}
	must.WriteFile(t, path, document.PDF(document.Lines("One page")), 0o644)
	if r, err := File(context.Background(), path, "roadmap.pdf"); err != nil || r.Text != "One page\n\n" || r.Pages != 1 {
		t.Fatalf("%+v %v", r, err)
	}
}

// What is not read says what it is, so a person knows what to do about it.
func TestPDFThatGivesNoText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.pdf")
	for _, c := range []struct {
		data []byte
		want string
	}{
		{document.PDF(nil, nil), "this PDF is a scan: its 2 pages hold pictures and no text"},
		{document.Locked(), "asks for a password"},
		{[]byte("no PDF"), "does not read as a PDF"},
	} {
		must.WriteFile(t, path, c.data, 0o644)
		if _, err := File(context.Background(), path, "a.pdf"); !errors.Is(err, ErrUnsupported) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("want %q, got %v", c.want, err)
		}
	}
	must.WriteFile(t, path, document.PDF(nil, nil), 0o644)
	var scan *ScanError
	if _, err := File(context.Background(), path, "a.pdf"); !errors.As(err, &scan) || scan.Pages != 2 {
		t.Fatalf("a scan is not known as one: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := File(ctx, path, "a.pdf"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled: %v", err)
	}
}

// A long document is read up to a bound and says where it stops.
func TestPDFStopsAtItsPageBound(t *testing.T) {
	pages := make([][]document.Text, maxPDFPages+5)
	for i := range pages {
		pages[i] = document.Lines("p")
	}
	path := filepath.Join(t.TempDir(), "long.pdf")
	must.WriteFile(t, path, document.PDF(pages...), 0o644)
	r, err := File(context.Background(), path, "long.pdf")
	if err != nil {
		t.Fatal(err)
	}
	// A slow machine may stop at the time bound first, which says so too.
	if r.Pages != maxPDFPages+5 || !strings.Contains(r.Text, "to 2005 are not shown: ") || strings.Contains(r.Text, "## Page 2001\n") {
		t.Fatalf("pages %d, end %q", r.Pages, r.Text[max(0, len(r.Text)-200):])
	}
}

// A cell reference past the widest column a spreadsheet has, XFD, is no
// spreadsheet's: following one padded the row with millions of empty
// fields, or overflowed the column number and panicked. The cell keeps the
// column it would have without a reference.
func TestXlsxIgnoresAColumnPastXFD(t *testing.T) {
	for _, ref := range []string{"ZZZZZ1", "ZZZZZZZZZZZZZZ1", "XFE1"} {
		path := zipFile(t, "wide.xlsx", map[string]string{
			"xl/worksheets/sheet1.xml": `<worksheet><row r="1"><c r="A1"><v>a</v></c><c r="` + ref + `"><v>b</v></c></row></worksheet>`,
		})
		r, err := File(context.Background(), path, "wide.xlsx")
		if err != nil || !strings.Contains(r.Text, "1: a\tb\n") {
			t.Fatalf("%s: got %d bytes %.80q (%v)", ref, len(r.Text), r.Text, err)
		}
	}
	if col, ok := cellColumn("XFD1"); !ok || col != 16383 {
		t.Fatalf("XFD1 is column %d, %v", col, ok)
	}
}
