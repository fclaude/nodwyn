package main

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"
)

// The everyday tasks' workbooks and Word documents are written and read
// here, from their text, so that what a task holds can be reviewed as code
// and no binary file is committed. The graders read with this file and not
// with internal/extract: a grader that shared the agent's reader would share
// its mistakes, and extract gives text for a model, not formulas or styles.

// sheet is one worksheet: its rows, first to last, from column A.
type sheet struct {
	name string
	rows [][]cell
}

// cell is one cell. A workbook's writer takes a string, a float64, an int or
// a formula; its reader gives text, the formula and whether it was a number.
type cell struct {
	text    string
	number  bool
	formula string // without the leading "=", or ""
}

func str(s string) cell { return cell{text: s} }
func num(f float64) cell {
	return cell{text: strconv.FormatFloat(f, 'f', -1, 64), number: true}
}

// calc is a formula with the value a spreadsheet program last worked out.
func calc(formula string, value float64) cell {
	c := num(value)
	c.formula = formula
	return c
}

const xmlHead = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

func escaped(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// packed is a zip of parts, in the order given and without times, so a
// task's file is the same bytes every time it is staged.
func packed(parts [][2]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, p := range parts {
		w, err := z.CreateHeader(&zip.FileHeader{Name: p[0], Method: zip.Deflate})
		if err == nil {
			_, err = io.WriteString(w, xmlHead+p[1])
		}
		if err != nil {
			panic(err) // a buffer does not fail
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return b.Bytes()
}

const (
	relsNS    = "http://schemas.openxmlformats.org/package/2006/relationships"
	typesNS   = "http://schemas.openxmlformats.org/package/2006/content-types"
	officeRel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
	sheetNS   = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
	wordNS    = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
)

// columnName is a column's letters, 0 for A.
func columnName(i int) string {
	name := ""
	for i++; i > 0; i = (i - 1) / 26 {
		name = string(rune('A'+(i-1)%26)) + name
	}
	return name
}

// workbook is an .xlsx of sheets, with its text in shared strings and its
// first row bold, as a spreadsheet program saves one.
func workbook(sheets ...sheet) []byte {
	var types, rels, list, shared strings.Builder
	var parts [][2]string
	index := map[string]int{}
	for n, s := range sheets {
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, n+1)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/worksheet" Target="worksheets/sheet%d.xml"/>`, n+1, officeRel, n+1)
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, escaped(s.name), n+1, n+1)
		var b strings.Builder
		fmt.Fprintf(&b, `<worksheet xmlns="%s"><sheetData>`, sheetNS)
		for r, row := range s.rows {
			fmt.Fprintf(&b, `<row r="%d">`, r+1)
			for c, v := range row {
				if v == (cell{}) {
					continue
				}
				style := ""
				if r == 0 {
					style = ` s="1"`
				}
				at := fmt.Sprintf(`r="%s%d"%s`, columnName(c), r+1, style)
				switch {
				case v.formula != "":
					fmt.Fprintf(&b, `<c %s><f>%s</f><v>%s</v></c>`, at, escaped(v.formula), v.text)
				case v.number:
					fmt.Fprintf(&b, `<c %s><v>%s</v></c>`, at, v.text)
				default:
					i, ok := index[v.text]
					if !ok {
						i = len(index)
						index[v.text] = i
						fmt.Fprintf(&shared, `<si><t xml:space="preserve">%s</t></si>`, escaped(v.text))
					}
					fmt.Fprintf(&b, `<c %s t="s"><v>%d</v></c>`, at, i)
				}
			}
			b.WriteString(`</row>`)
		}
		b.WriteString(`</sheetData></worksheet>`)
		parts = append(parts, [2]string{fmt.Sprintf("xl/worksheets/sheet%d.xml", n+1), b.String()})
	}
	n := len(sheets)
	fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="%s/styles" Target="styles.xml"/><Relationship Id="rId%d" Type="%s/sharedStrings" Target="sharedStrings.xml"/>`, n+1, officeRel, n+2, officeRel)
	return packed(append([][2]string{
		{"[Content_Types].xml", `<Types xmlns="` + typesNS + `"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/><Override PartName="/xl/sharedStrings.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sharedStrings+xml"/>` + types.String() + `</Types>`},
		{"_rels/.rels", `<Relationships xmlns="` + relsNS + `"><Relationship Id="rId1" Type="` + officeRel + `/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<workbook xmlns="` + sheetNS + `" xmlns:r="` + officeRel + `"><sheets>` + list.String() + `</sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="` + relsNS + `">` + rels.String() + `</Relationships>`},
		{"xl/styles.xml", `<styleSheet xmlns="` + sheetNS + `"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border><left/><right/><top/><bottom/><diagonal/></border></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`},
		{"xl/sharedStrings.xml", fmt.Sprintf(`<sst xmlns="%s" count="%d" uniqueCount="%d">%s</sst>`, sheetNS, len(index), len(index), shared.String())},
	}, parts...))
}

// maxPart is the most of one part of a package that is read: a small file
// can unpack to a very large one.
const maxPart = 16 << 20

// parts are the XML parts of a zip package, by name.
func packageParts(data []byte) (map[string][]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("it is not an Office file: %v", err)
	}
	parts := map[string][]byte{}
	for _, f := range z.File {
		if ext := path.Ext(f.Name); ext != ".xml" && ext != ".rels" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(r, maxPart))
		r.Close()
		if err != nil {
			return nil, err
		}
		parts[strings.TrimPrefix(f.Name, "/")] = raw
	}
	return parts, nil
}

type xmlText struct {
	Text string `xml:"t"`
	Runs []struct {
		Text string `xml:"t"`
	} `xml:"r"`
}

func (t xmlText) String() string {
	s := t.Text
	for _, r := range t.Runs {
		s += r.Text
	}
	return s
}

// readWorkbook reads an .xlsx as any program may have written it: shared,
// inline or formula strings, cells in any columns, sheets where the
// workbook's relationships put them. A row the file leaves out is an empty
// one here, so a row's place in the slice is its number less one.
func readWorkbook(data []byte) ([]sheet, error) {
	parts, err := packageParts(data)
	if err != nil {
		return nil, err
	}
	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(parts["xl/workbook.xml"], &book); err != nil {
		return nil, fmt.Errorf("it has no workbook: %v", err)
	}
	var rels struct {
		Rel []struct {
			ID     string `xml:"Id,attr"`
			Target string `xml:"Target,attr"`
		} `xml:"Relationship"`
	}
	if err := xml.Unmarshal(parts["xl/_rels/workbook.xml.rels"], &rels); err != nil {
		return nil, fmt.Errorf("its workbook names no sheets: %v", err)
	}
	target := map[string]string{}
	for _, r := range rels.Rel {
		if strings.HasPrefix(r.Target, "/") {
			target[r.ID] = strings.TrimPrefix(r.Target, "/")
		} else {
			target[r.ID] = path.Join("xl", r.Target)
		}
	}
	var shared struct {
		Items []xmlText `xml:"si"`
	}
	if raw, ok := parts["xl/sharedStrings.xml"]; ok {
		if err := xml.Unmarshal(raw, &shared); err != nil {
			return nil, err
		}
	}
	var sheets []sheet
	for _, s := range book.Sheets {
		var ws struct {
			Rows []struct {
				N     int `xml:"r,attr"`
				Cells []struct {
					Ref     string  `xml:"r,attr"`
					Type    string  `xml:"t,attr"`
					Value   string  `xml:"v"`
					Formula string  `xml:"f"`
					Inline  xmlText `xml:"is"`
				} `xml:"c"`
			} `xml:"sheetData>row"`
		}
		raw, ok := parts[target[s.ID]]
		if !ok {
			return nil, fmt.Errorf("the sheet %s is not in the file", s.Name)
		}
		if err := xml.Unmarshal(raw, &ws); err != nil {
			return nil, err
		}
		out := sheet{name: s.Name}
		for i, r := range ws.Rows {
			at := r.N - 1
			if r.N == 0 {
				at = i
			}
			if at > 1<<16 {
				return nil, fmt.Errorf("the sheet %s has a row %d", s.Name, r.N)
			}
			for len(out.rows) <= at {
				out.rows = append(out.rows, nil)
			}
			for j, c := range r.Cells {
				col := j
				if c.Ref != "" {
					col = columnOf(c.Ref)
				}
				if col < 0 || col > 1<<14 {
					return nil, fmt.Errorf("the sheet %s has a cell %s", s.Name, c.Ref)
				}
				v := cell{text: c.Value, formula: strings.TrimPrefix(c.Formula, "="), number: c.Type == "" || c.Type == "n"}
				switch c.Type {
				case "s":
					n, err := strconv.Atoi(strings.TrimSpace(c.Value))
					if err != nil || n < 0 || n >= len(shared.Items) {
						return nil, fmt.Errorf("the cell %s names no text", c.Ref)
					}
					v.text = shared.Items[n].String()
				case "inlineStr":
					v.text = c.Inline.String()
				}
				if v.number && v.text == "" && v.formula == "" {
					continue // a cell with a style and nothing in it
				}
				for len(out.rows[at]) <= col {
					out.rows[at] = append(out.rows[at], cell{})
				}
				out.rows[at][col] = v
			}
		}
		sheets = append(sheets, out)
	}
	return sheets, nil
}

// columnOf is the column of a reference such as "BC12", from 0.
func columnOf(ref string) int {
	n := 0
	for _, r := range ref {
		if r < 'A' || r > 'Z' || n > 1<<14 {
			break
		}
		n = n*26 + int(r-'A') + 1
	}
	return n - 1
}

// paragraph is one paragraph of a Word document: the text of its runs and
// its style ("Heading1"), or "" for the body's. A table's cells are
// paragraphs too, with inTable set.
type paragraph struct {
	runs    []string
	style   string
	inTable bool
}

func (p paragraph) text() string { return strings.Join(p.runs, "") }

// document is what a Word file says: its body in order, how many tables it
// has, and its headers and footers.
type document struct {
	body    []paragraph
	tables  int
	headers []string
	footers []string
}

// para is a paragraph of the body, its text in the runs given: Word splits a
// line into runs at an edit or a change of formatting, so a name is often in
// two of them.
func para(runs ...string) paragraph { return paragraph{runs: runs} }

func heading(level int, text string) paragraph {
	return paragraph{runs: []string{text}, style: "Heading" + strconv.Itoa(level)}
}

func wordParagraph(p paragraph) string {
	var b strings.Builder
	b.WriteString(`<w:p>`)
	if p.style != "" {
		fmt.Fprintf(&b, `<w:pPr><w:pStyle w:val="%s"/></w:pPr>`, p.style)
	}
	for _, r := range p.runs {
		fmt.Fprintf(&b, `<w:r><w:t xml:space="preserve">%s</w:t></w:r>`, escaped(r))
	}
	b.WriteString(`</w:p>`)
	return b.String()
}

// wordFile is a .docx: body, then a table of rows, then what follows it, with
// one header and one footer.
func wordFile(body []paragraph, table [][]string, after []paragraph, header, footer paragraph) []byte {
	var b strings.Builder
	for _, p := range body {
		b.WriteString(wordParagraph(p))
	}
	if len(table) > 0 {
		b.WriteString(`<w:tbl><w:tblPr><w:tblStyle w:val="TableGrid"/><w:tblW w:w="0" w:type="auto"/></w:tblPr><w:tblGrid>`)
		for range table[0] {
			b.WriteString(`<w:gridCol w:w="3000"/>`)
		}
		b.WriteString(`</w:tblGrid>`)
		for _, row := range table {
			b.WriteString(`<w:tr>`)
			for _, c := range row {
				b.WriteString(`<w:tc><w:tcPr><w:tcW w:w="3000" w:type="dxa"/></w:tcPr>` + wordParagraph(para(c)) + `</w:tc>`)
			}
			b.WriteString(`</w:tr>`)
		}
		b.WriteString(`</w:tbl>`)
	}
	for _, p := range after {
		b.WriteString(wordParagraph(p))
	}
	const part = `application/vnd.openxmlformats-officedocument.wordprocessingml.`
	style := func(id, name string, size int) string {
		return fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="%s"><w:name w:val="%s"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="%d"/></w:rPr></w:style>`, id, name, size)
	}
	return packed([][2]string{
		{"[Content_Types].xml", `<Types xmlns="` + typesNS + `"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="` + part + `document.main+xml"/><Override PartName="/word/styles.xml" ContentType="` + part + `styles+xml"/><Override PartName="/word/header1.xml" ContentType="` + part + `header+xml"/><Override PartName="/word/footer1.xml" ContentType="` + part + `footer+xml"/></Types>`},
		{"_rels/.rels", `<Relationships xmlns="` + relsNS + `"><Relationship Id="rId1" Type="` + officeRel + `/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/document.xml", `<w:document xmlns:w="` + wordNS + `" xmlns:r="` + officeRel + `"><w:body>` + b.String() + `<w:sectPr><w:headerReference w:type="default" r:id="rId2"/><w:footerReference w:type="default" r:id="rId3"/><w:pgSz w:w="11906" w:h="16838"/></w:sectPr></w:body></w:document>`},
		{"word/_rels/document.xml.rels", `<Relationships xmlns="` + relsNS + `"><Relationship Id="rId1" Type="` + officeRel + `/styles" Target="styles.xml"/><Relationship Id="rId2" Type="` + officeRel + `/header" Target="header1.xml"/><Relationship Id="rId3" Type="` + officeRel + `/footer" Target="footer1.xml"/></Relationships>`},
		{"word/styles.xml", `<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` + style("Heading1", "heading 1", 32) + style("Heading2", "heading 2", 26) + `<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/></w:style></w:styles>`},
		{"word/header1.xml", `<w:hdr xmlns:w="` + wordNS + `">` + wordParagraph(header) + `</w:hdr>`},
		{"word/footer1.xml", `<w:ftr xmlns:w="` + wordNS + `">` + wordParagraph(footer) + `</w:ftr>`},
	})
}

// readDocument reads a .docx: the paragraphs with text in them, the tables,
// the headers and the footers.
func readDocument(data []byte) (document, error) {
	var d document
	parts, err := packageParts(data)
	if err != nil {
		return d, err
	}
	raw, ok := parts["word/document.xml"]
	if !ok {
		return d, errors.New("it is not a Word document")
	}
	if d.body, d.tables, err = wordText(raw); err != nil {
		return d, err
	}
	var names []string
	for name := range parts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		header, footer := strings.HasPrefix(name, "word/header"), strings.HasPrefix(name, "word/footer")
		if !header && !footer {
			continue
		}
		ps, _, err := wordText(parts[name])
		if err != nil {
			return d, err
		}
		for _, p := range ps {
			if header {
				d.headers = append(d.headers, p.text())
			} else {
				d.footers = append(d.footers, p.text())
			}
		}
	}
	return d, nil
}

func wordText(raw []byte) (body []paragraph, tables int, err error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var p paragraph
	inText, depth := false, 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return body, tables, nil
		}
		if err != nil {
			return nil, 0, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "tbl":
				depth++
				tables++
			case "p":
				p = paragraph{inTable: depth > 0}
			case "pStyle":
				for _, a := range t.Attr {
					if a.Name.Local == "val" {
						p.style = a.Value
					}
				}
			case "t":
				inText = true
			case "tab", "br":
				p.runs = append(p.runs, " ")
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "tbl":
				depth--
			case "t":
				inText = false
			case "p":
				if strings.TrimSpace(p.text()) != "" {
					body = append(body, p)
				}
			}
		case xml.CharData:
			if inText {
				p.runs = append(p.runs, string(t))
			}
		}
	}
}
