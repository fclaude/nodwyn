package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

func text(t *testing.T, name string, raw []byte) (Result, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	must.WriteFile(t, path, raw, 0o644)
	return File(context.Background(), path, name)
}

// A contract's clauses are numbered by Word, which stores no number with
// them, and its tables are rows: both are text here, as they are on paper.
func TestDocxReadsHeadingsListsAndTables(t *testing.T) {
	p := func(props, text string) string {
		return "<w:p><w:pPr>" + props + `</w:pPr><w:r><w:t xml:space="preserve">` + text + "</w:t></w:r></w:p>"
	}
	item := func(level int) string {
		return fmt.Sprintf(`<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="7"/></w:numPr>`, level)
	}
	r, err := text(t, "contract.docx", document.Zip(map[string]string{
		"word/styles.xml": `<w:styles xmlns:w="w"><w:style w:styleId="berschrift1"><w:name w:val="heading 1"/></w:style></w:styles>`,
		"word/numbering.xml": `<w:numbering xmlns:w="w"><w:abstractNum w:abstractNumId="3">` +
			`<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/></w:lvl>` +
			`<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="lowerLetter"/><w:lvlText w:val="%1(%2)"/></w:lvl>` +
			`</w:abstractNum><w:abstractNum w:abstractNumId="4"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/><w:lvlText w:val="x"/></w:lvl></w:abstractNum>` +
			`<w:num w:numId="7"><w:abstractNumId w:val="3"/></w:num><w:num w:numId="8"><w:abstractNumId w:val="4"/></w:num></w:numbering>`,
		"word/document.xml": `<w:document xmlns:w="w"><w:body>` +
			p(`<w:pStyle w:val="berschrift1"/>`, "Lease") +
			p(item(0), "Term") + p(item(1), "One year") + p(item(1), "Renewable") + p(item(0), "Rent") + p(item(1), "Monthly") +
			p(`<w:numPr><w:ilvl w:val="0"/><w:numId w:val="8"/></w:numPr>`, "Keys") +
			`<w:tbl><w:tr><w:tc>` + p("", "Month") + `</w:tc><w:tc>` + p("", "Due") + p("", "(EUR)") + `</w:tc></w:tr>` +
			`<w:tr><w:tc>` + p("", "January") + `</w:tc><w:tc>` + p("", "900") + `</w:tc></w:tr></w:tbl>` +
			`<w:p><w:r><w:t>Signed</w:t></w:r><w:del><w:r><w:delText>gone</w:delText></w:r></w:del><w:moveFrom><w:r><w:t>moved</w:t></w:r></w:moveFrom></w:p>` +
			`</w:body></w:document>`,
	}))
	want := "# Lease\n1. Term\n  1(a) One year\n  1(b) Renewable\n2. Rent\n  2(a) Monthly\n- Keys\nMonth\tDue (EUR)\nJanuary\t900\n\nSigned\n"
	if err != nil || r.Text != want || r.About() != "Word document" {
		t.Fatalf("got %q\nwant %q (%v)", r.Text, want, err)
	}
}

// Word starts a list afresh by an override in the list, not in what it
// shares with the others.
func TestDocxListsThatStartAfresh(t *testing.T) {
	item := func(list int) string {
		return fmt.Sprintf(`<w:p><w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="%d"/></w:numPr></w:pPr><w:r><w:t>x</w:t></w:r></w:p>`, list)
	}
	r, err := text(t, "a.docx", document.Zip(map[string]string{
		"word/numbering.xml": `<w:numbering xmlns:w="w"><w:abstractNum w:abstractNumId="0"><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1)"/></w:lvl></w:abstractNum>` +
			`<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="0"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="5"/></w:lvlOverride></w:num></w:numbering>`,
		"word/document.xml": `<w:document xmlns:w="w"><w:body>` + item(1) + item(1) + item(2) + item(1) + `</w:body></w:document>`,
	}))
	if err != nil || r.Text != "1) x\n2) x\n5) x\n3) x\n" {
		t.Fatalf("%q %v", r.Text, err)
	}
}

// A date is stored as a number of days, and reads as the date a person
// sees; a formula is not shown, only the value it had.
func TestXlsxShowsDatesAsDatesAndNoFormula(t *testing.T) {
	r, err := text(t, "invoices.xlsx", document.Zip(map[string]string{
		"xl/styles.xml": `<styleSheet><numFmts><numFmt numFmtId="170" formatCode="[$-409]d\-mmm\-yy"/><numFmt numFmtId="171" formatCode="&quot;day&quot; 0.00"/></numFmts>` +
			`<cellStyleXfs><xf numFmtId="14"/></cellStyleXfs><cellXfs><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="170"/><xf numFmtId="22"/><xf numFmtId="171"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml": `<worksheet><sheetData><row r="1"><c r="A1"><v>46012</v></c><c r="B1" s="1"><v>46012</v></c><c r="C1" s="2"><v>46012</v></c><c r="D1" s="3"><v>46012.5</v></c>` +
			`<c r="E1" s="4"><v>3</v></c><c r="F1" t="b"><v>1</v></c><c r="G1"><f>WEBSERVICE("https://example.com")</f><v>7</v></c></row></sheetData></worksheet>`,
	}))
	want := "## Sheet 1\n1: 46012\t2025-12-21\t2025-12-21\t2025-12-21 12:00:00\t3\tTRUE\t7\n\n"
	if err != nil || r.Text != want || r.About() != "spreadsheet, 1 sheet" {
		t.Fatalf("got %q\nwant %q (%v)", r.Text, want, err)
	}
}

// A file that names one long string from thousands of cells unpacks within
// its bound and reads far past it: the text stops, and says so.
func TestAStringNamedManyTimesIsBounded(t *testing.T) {
	r, err := text(t, "wide.xlsx", document.Zip(map[string]string{
		"xl/sharedStrings.xml":     "<sst><si><t>" + strings.Repeat("a", 1<<20) + "</t></si></sst>",
		"xl/worksheets/sheet1.xml": "<worksheet><sheetData>" + strings.Repeat(`<row><c t="s"><v>0</v></c></row>`, 5000) + "</sheetData></worksheet>",
	}))
	if err != nil || len(r.Text) > maxText+200 || !strings.Contains(r.Text[len(r.Text)-100:], "[the rest is not shown") {
		t.Fatalf("%d bytes, %v", len(r.Text), err)
	}
}

// The sizes a zip declares are the attacker's word. Two that add up to
// nothing past 2^64 are refused, and a part that unpacks to more than it
// says is not read past what it says.
func TestAZipThatLiesAboutItsSizesIsRefused(t *testing.T) {
	r := &zip.Reader{File: []*zip.File{
		{FileHeader: zip.FileHeader{Name: "a", UncompressedSize64: 1 << 63}},
		{FileHeader: zip.FileHeader{Name: "b", UncompressedSize64: 1 << 63}},
	}}
	if err := unpackBound(r); err == nil {
		t.Fatal("two sizes that wrap to 0 passed")
	}
	raw := document.Docx(strings.Repeat("a", 1<<20))
	// The size in the central directory, 24 bytes past its signature.
	at := bytes.Index(raw, []byte("PK\x01\x02"))
	if at < 0 {
		t.Fatal("setup: no central directory")
	}
	binary.LittleEndian.PutUint32(raw[at+24:], 100)
	if got, err := text(t, "small.docx", raw); err == nil {
		t.Fatalf("read %d bytes of a part that says it is 100", len(got.Text))
	}
}

// A document read in ranges is read once: what is kept goes by its bytes, so
// a file changed under the same name is read again.
func TestTheTextKeptIsTheContents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.docx")
	for _, words := range []string{"first", "other", "first"} {
		must.WriteFile(t, path, document.Docx(words), 0o644)
		if r, err := File(context.Background(), path, "a.docx"); err != nil || r.Text != words+"\n" {
			t.Fatalf("want %q, got %q %v", words, r.Text, err)
		}
	}
}

func TestIsDocumentGoesByNameAndContent(t *testing.T) {
	dir := t.TempDir()
	for name, c := range map[string]struct {
		raw  []byte
		want bool
	}{
		"a.pdf":     {document.PDF(document.Lines("x")), true},
		"mail.pdf":  {append([]byte("\r\n\r\n"), document.PDF(document.Lines("x"))...), true},
		"notes.pdf": {[]byte("only called a PDF"), false},
		"a.docx":    {document.Docx("x"), true},
		"b.docx":    {[]byte("text"), false},
		"a.zip":     {document.Docx("x"), false},
	} {
		must.WriteFile(t, filepath.Join(dir, name), c.raw, 0o644)
		if got := IsDocument(filepath.Join(dir, name)); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
