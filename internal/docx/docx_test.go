package docx

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/extract"
	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

func picture(name string) (Image, string) {
	switch name {
	case "fig%20one.jpg":
		return Image{Data: document.Scan(), Format: "JPEG", Width: 2000, Height: 1000}, ""
	}
	return Image{}, "no such file"
}

func convert(t *testing.T, source string) (Result, map[string]string) {
	t.Helper()
	r, err := FromMarkdown([]byte(source), picture)
	if err != nil {
		t.Fatal(err)
	}
	return r, checkPackage(t, r.Document)
}

// checkPackage checks what Word refuses a file for, and what would make it
// offer to repair one: a part that is not well formed or has no type, a
// relationship to nothing, a style, list, note or bookmark that is used and
// not defined, an id used twice, a cell without a paragraph.
func checkPackage(t *testing.T, raw []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string]string{}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		rc.Close()
		if _, twice := parts[f.Name]; twice {
			t.Fatalf("%s is in the package twice", f.Name)
		}
		parts[f.Name] = string(b)
	}
	if z.File[0].Name != "[Content_Types].xml" {
		t.Fatalf("the first part is %s", z.File[0].Name)
	}
	types := parts["[Content_Types].xml"]
	for name, body := range parts {
		ext := strings.TrimPrefix(path.Ext(name), ".")
		if !strings.Contains(types, `PartName="/`+name+`"`) && !strings.Contains(types, `Extension="`+ext+`"`) {
			t.Errorf("%s has no content type", name)
		}
		if ext != "xml" && ext != "rels" {
			continue
		}
		d := xml.NewDecoder(strings.NewReader(body))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
	}
	all := func(pattern, body string) []string {
		var out []string
		for _, m := range regexp.MustCompile(pattern).FindAllStringSubmatch(body, -1) {
			out = append(out, m[1])
		}
		return out
	}
	for name, body := range parts {
		if path.Ext(name) != ".rels" {
			continue
		}
		base := path.Dir(path.Dir(name))
		for _, m := range regexp.MustCompile(`Target="([^"]*)"( TargetMode="External")?`).FindAllStringSubmatch(body, -1) {
			if m[2] == "" {
				if _, ok := parts[path.Join(base, m[1])]; !ok {
					t.Errorf("%s names %s, which is not there", name, m[1])
				}
			}
		}
	}
	for _, name := range []string{"word/document.xml", "word/footnotes.xml"} {
		body := parts[name]
		rels := parts["word/_rels/"+path.Base(name)+".rels"]
		for _, id := range all(`r:(?:id|embed)="([^"]*)"`, body) {
			if !strings.Contains(rels, `Id="`+id+`"`) {
				t.Errorf("%s uses the relationship %s, which is not defined", name, id)
			}
		}
		for _, id := range all(`<w:(?:pStyle|rStyle|tblStyle) w:val="([^"]*)"`, body) {
			if !strings.Contains(parts["word/styles.xml"], `w:styleId="`+id+`"`) {
				t.Errorf("%s uses the style %s, which is not defined", name, id)
			}
		}
		for _, id := range all(`<w:numId w:val="([^"]*)"`, body) {
			if !strings.Contains(parts["word/numbering.xml"], `<w:num w:numId="`+id+`"`) {
				t.Errorf("%s uses the list %s, which is not defined", name, id)
			}
		}
		for _, id := range all(`<w:footnoteReference w:id="([^"]*)"`, body) {
			if !strings.Contains(parts["word/footnotes.xml"], `<w:footnote w:id="`+id+`"`) {
				t.Errorf("%s uses the note %s, which is not defined", name, id)
			}
		}
		for _, to := range all(`w:anchor="([^"]*)"`, body) {
			if !strings.Contains(body, `w:name="`+to+`"`) {
				t.Errorf("%s links to %s, which is not in it", name, to)
			}
		}
		if cells := all(`(?s)<w:tc>(.*?)</w:tc>`, body); strings.Contains(strings.Join(cells, "|"), "</w:tcPr>|") {
			t.Errorf("%s has a cell without a paragraph", name)
		}
	}
	seen := map[string]bool{}
	for _, id := range all(`<wp:docPr id="([^"]*)"`, parts["word/document.xml"]+parts["word/footnotes.xml"]) {
		if seen[id] {
			t.Errorf("two pictures have the id %s", id)
		}
		seen[id] = true
	}
	return parts
}

const sample = `---
title: "Site visit: north & south"
author: A. Person
---

# Findings

The *first* visit was **very _good_**, ~~late~~ and cost ` + "`a < b`" + `; see [the site](https://example.com/?a=1&b=2),
[below](#next-steps), <mailto:a@example.com> or https://example.org.[^1]

1. Measure
2. Order
   - glass
   - frames

     Oak, if there is any.
3. Build

7. Seven
8. Eight

| Item | Count | Price |
|:-----|:-----:|------:|
| Glass \| clear | 4 | 12.50 |
| Oak<br>board | **2** | |

> Quoted, and
> 1. numbered

` + "```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```" + `

![The north wall](fig%20one.jpg)
![Missing wall](gone.png)

---

## Next steps

- [x] Call
- [ ] Write

Line one  
line two &amp; \*not bold\*

[^1]: Prices are of **May**.
`

// What is written is read back by the reader nodwyn has for Word files, with
// its headings, numbers and rows, and is a package Word opens.
func TestADocumentReadsBackAsItWasWritten(t *testing.T) {
	r, parts := convert(t, sample)
	file := filepath.Join(t.TempDir(), "a.docx")
	must.WriteFile(t, file, r.Document, 0o644)
	got, err := extract.File(context.Background(), file, "a.docx")
	if err != nil {
		t.Fatal(err)
	}
	want := `# Site visit: north & south
A. Person
# Findings
The first visit was very good, late and cost a < b; see the site, below, mailto:a@example.com or https://example.org.
1. Measure
2. Order
  - glass
  - frames
Oak, if there is any.
3. Build
4. Seven
5. Eight
Item	Count	Price
Glass | clear	4	12.50
Oak board	2


Quoted, and
1. numbered
func main() {
	println("hi")
}
[picture: The north wall] Missing wall

## Next steps
- ☒ Call
- ☐ Write
Line one
line two & *not bold*
`
	if got.Text != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got.Text, want)
	}
	if len(r.Dropped) != 1 || r.Dropped[0] != "gone.png (no such file)" || r.Raw {
		t.Fatalf("dropped %q, raw %v", r.Dropped, r.Raw)
	}
	body := parts["word/document.xml"]
	for _, want := range []string{
		`<w:rPr><w:b/><w:i/></w:rPr><w:t xml:space="preserve">good</w:t>`,
		`<w:strike/>`, `<w:rStyle w:val="CodeCharacter"/>`, `<w:jc w:val="right"/>`, `<w:tblHeader/>`,
		`descr="The north wall"`, `<wp:extent cx="5731510" cy="2865755"/>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in the document", want)
		}
	}
	if !strings.Contains(parts["word/footnotes.xml"], "Prices are of ") {
		t.Error("the note is not in the notes")
	}
	if !strings.Contains(parts["word/_rels/document.xml.rels"], `Target="https://example.com/?a=1&amp;b=2" TargetMode="External"`) {
		t.Errorf("the link: %s", parts["word/_rels/document.xml.rels"])
	}
	if !strings.Contains(parts["docProps/core.xml"], "<dc:title>Site visit: north &amp; south</dc:title>") {
		t.Errorf("the title: %s", parts["docProps/core.xml"])
	}
	// The scan before a document leaves the computer reads every part.
	if _, err := extract.AllText(r.Document, "a.docx"); err != nil {
		t.Errorf("the outgoing scan refuses it: %v", err)
	}
}

// Nothing in the source becomes markup, a field, or something a program
// opens by itself: it is text, and a link goes to a page or an address only.
func TestNothingInTheSourceIsInterpreted(t *testing.T) {
	r, parts := convert(t, `
<w:fldSimple w:instr="INCLUDEPICTURE http://evil.example/x"/>

Hello <iframe src="http://evil.example/"></iframe> <!-- a note --> </w:t></w:r></w:p><w:p>

[run](file:///etc/passwd) [share](\\\\evil.example\\share) [js](javascript:alert(1)) [rel](other.md) [q](https://example.com/"><evil/>)

![pixel](https://evil.example/pixel.png) ![" onclick="](x"><evil/>)

`+"bell\x07 \x00 and \ufffe\n")
	all := ""
	for name, body := range parts {
		if strings.Contains(body, "<iframe") || strings.Contains(body, "<w:fld") || strings.Contains(body, "<evil") || strings.Contains(body, "<w:instrText") {
			t.Errorf("%s holds markup of the source's", name)
		}
		all += body
	}
	rels := parts["word/_rels/document.xml.rels"]
	for _, m := range regexp.MustCompile(`Target="([^"]*)" TargetMode="External"`).FindAllStringSubmatch(rels, -1) {
		if !strings.HasPrefix(m[1], "https://example.com/") && !strings.HasPrefix(m[1], "http://evil.example/") {
			t.Errorf("a link to %s", m[1])
		}
	}
	if strings.Contains(all, "file:///") || strings.Contains(all, "a note") {
		t.Error("a refused link or a comment is in the document")
	}
	if !r.Raw || len(r.Dropped) != 2 {
		t.Errorf("raw %v, dropped %q", r.Raw, r.Dropped)
	}
	if !strings.Contains(parts["word/document.xml"], "&lt;iframe") {
		t.Error("the markup is not shown as text")
	}
}

// A source made to nest, or to be slow to parse, ends in an error or a
// document, soon, and never in the end of the process.
func TestAHostileSourceEnds(t *testing.T) {
	for name, source := range map[string]string{
		"quotes":   strings.Repeat(">", 1<<20) + "x",
		"lists":    strings.Repeat("- ", 1<<18) + "x",
		"numbers":  strings.Repeat("1. ", 1<<18) + "x",
		"emphasis": strings.Repeat("*a ", 1<<16) + strings.Repeat("a* ", 1<<16),
		"stars":    strings.Repeat("**a", 1<<17),
		"brackets": strings.Repeat("[", 1<<17) + strings.Repeat("](x)", 1<<10),
		"images":   strings.Repeat("![", 1<<12) + "a" + strings.Repeat("](x)", 1<<12),
		"ticks":    strings.Repeat("`a``", 1<<16),
		"rows":     "|a|\n|-|\n" + strings.Repeat("|"+strings.Repeat("a|", 50)+"\n", 1<<12),
	} {
		began := time.Now()
		r, err := FromMarkdown([]byte(source), picture)
		if took := time.Since(began); took > 20*time.Second {
			t.Errorf("%s took %s", name, took)
		}
		if err == nil {
			checkPackage(t, r.Document)
		}
		t.Logf("%s: %d bytes, %v, %s", name, len(r.Document), err, time.Since(began).Round(time.Millisecond))
	}
	if _, err := FromMarkdown(make([]byte, MaxSource+1), picture); err == nil {
		t.Error("a source past the bound was converted")
	}
	// A wide table's underline and a long rule are no nesting.
	convert(t, "| a | b |\n|"+strings.Repeat("-", 300)+"|"+strings.Repeat("-", 300)+"|\n| 1 | 2 |\n\n"+strings.Repeat("- ", 300)+"\n")
}

// Every list counts from its own number, and one in a quote stands in it.
func TestListsCountForThemselves(t *testing.T) {
	_, parts := convert(t, "3. a\n4. b\n\ntext\n\n1. c\n   1. d\n")
	n := parts["word/numbering.xml"]
	for i, want := range []string{`<w:lvl w:ilvl="0"><w:start w:val="3"/>`, `<w:lvl w:ilvl="0"><w:start w:val="1"/>`, `<w:lvl w:ilvl="1"><w:start w:val="1"/>`} {
		_, own, _ := strings.Cut(n, fmt.Sprintf(`<w:abstractNum w:abstractNumId="%d">`, i+1))
		own, _, _ = strings.Cut(own, "</w:abstractNum>")
		if !strings.Contains(own, want) || !strings.Contains(n, fmt.Sprintf(`<w:num w:numId="%d"><w:abstractNumId w:val="%d"/>`, i+2, i+1)) {
			t.Errorf("list %d does not start as %s: %s", i+2, want, n)
		}
	}
}

// Another reader's opinion, where there is one: textutil is part of macOS and
// pandoc is not nodwyn's.
func TestOtherReadersOpenIt(t *testing.T) {
	r, _ := convert(t, sample)
	file := filepath.Join(t.TempDir(), "a.docx")
	must.WriteFile(t, file, r.Document, 0o644)
	if keep := os.Getenv("NODWYN_TEST_KEEP_DOCX"); keep != "" {
		must.WriteFile(t, keep, r.Document, 0o644)
	}
	read := false
	for _, argv := range [][]string{{"textutil", "-convert", "txt", "-stdout", file}, {"pandoc", "--from=docx", "--to=plain", "--wrap=none", file}} {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		out, err := exec.Command(argv[0], argv[1:]...).CombinedOutput()
		if err != nil {
			t.Errorf("%s: %v\n%s", argv[0], err, out)
			continue
		}
		read = true
		for _, want := range []string{"Findings", "Glass | clear", "12.50", "Oak, if there is any.", "println"} {
			if !strings.Contains(string(out), want) {
				t.Errorf("%s does not read %q:\n%s", argv[0], want, out)
			}
		}
	}
	if !read {
		t.Skip("neither textutil nor pandoc is here")
	}
}
