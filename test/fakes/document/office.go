package document

import (
	"archive/zip"
	"bytes"
	"fmt"
	"sort"
	"strings"
)

// Zip packs the parts of an Office file, by name.
func Zip(parts map[string]string) []byte {
	var names []string
	for n := range parts {
		names = append(names, n)
	}
	sort.Strings(names)
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for _, n := range names {
		w, err := z.Create(n)
		if err == nil {
			_, err = w.Write([]byte(parts[n]))
		}
		if err != nil {
			panic(err) // a zip in memory
		}
	}
	if err := z.Close(); err != nil {
		panic(err)
	}
	return out.Bytes()
}

// Docx is a Word document of paragraphs. A "|" in one cuts it into runs, as
// Word cuts a line wherever it was edited.
func Docx(paragraphs ...string) []byte {
	var b strings.Builder
	b.WriteString(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`)
	for _, p := range paragraphs {
		b.WriteString("<w:p>")
		for _, run := range strings.Split(p, "|") {
			b.WriteString(`<w:r><w:t xml:space="preserve">` + xmlText(run) + `</w:t></w:r>`)
		}
		b.WriteString("</w:p>")
	}
	b.WriteString("</w:body></w:document>")
	return Zip(map[string]string{"word/document.xml": b.String()})
}

// Sheet is a sheet of a workbook: its name and its rows.
type Sheet struct {
	Name string
	Rows [][]string
}

// Xlsx is a workbook whose cells are strings.
func Xlsx(sheets ...Sheet) []byte {
	parts := map[string]string{}
	var list, rels strings.Builder
	for i, s := range sheets {
		fmt.Fprintf(&list, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, xmlText(s.Name), i+1, i+1)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Target="worksheets/sheet%d.xml"/>`, i+1, i+1)
		var b strings.Builder
		for r, row := range s.Rows {
			fmt.Fprintf(&b, `<row r="%d">`, r+1)
			for _, c := range row {
				b.WriteString(`<c t="inlineStr"><is><t>` + xmlText(c) + `</t></is></c>`)
			}
			b.WriteString("</row>")
		}
		parts[fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)] = "<worksheet><sheetData>" + b.String() + "</sheetData></worksheet>"
	}
	parts["xl/workbook.xml"] = `<workbook xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets>` + list.String() + `</sheets></workbook>`
	parts["xl/_rels/workbook.xml.rels"] = "<Relationships>" + rels.String() + "</Relationships>"
	return Zip(parts)
}

func xmlText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
