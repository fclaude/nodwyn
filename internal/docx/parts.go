package docx

import (
	"fmt"
	"strings"
)

// The parts of a Word document that do not depend on its text.

const contentTypes = `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="xml" ContentType="application/xml"/>` +
	`<Default Extension="png" ContentType="image/png"/>` +
	`<Default Extension="jpeg" ContentType="image/jpeg"/>` +
	`<Default Extension="gif" ContentType="image/gif"/>` +
	`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
	`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
	`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>` +
	`<Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/>` +
	`<Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/>` +
	`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`

const wordSpace = ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

// settings says the document is of today's Word, which otherwise opens it in
// compatibility mode, and names the notes' separators.
const settings = `<w:settings` + wordSpace + `><w:defaultTabStop w:val="720"/><w:characterSpacingControl w:val="doNotCompress"/>` +
	`<w:footnotePr><w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr>` +
	`<w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`

// styles are the ones the document uses, under the names Word knows them by,
// so that its own gallery changes them.
var styles = func() string {
	var b strings.Builder
	b.WriteString(`<w:styles` + wordSpace + `><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:eastAsia="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/><w:sz w:val="22"/><w:szCs w:val="22"/></w:rPr></w:rPrDefault>` +
		`<w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="264" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>`)
	paragraph := func(id, name, based, next, props, text string) {
		def := ""
		if id == "Normal" {
			def = ` w:default="1"`
		}
		fmt.Fprintf(&b, `<w:style w:type="paragraph"%s w:styleId="%s"><w:name w:val="%s"/>`, def, id, name)
		if based != "" {
			fmt.Fprintf(&b, `<w:basedOn w:val="%s"/>`, based)
		}
		if next != "" {
			fmt.Fprintf(&b, `<w:next w:val="%s"/>`, next)
		}
		b.WriteString(`<w:qFormat/>`)
		if props != "" {
			b.WriteString("<w:pPr>" + props + "</w:pPr>")
		}
		if text != "" {
			b.WriteString("<w:rPr>" + text + "</w:rPr>")
		}
		b.WriteString("</w:style>")
	}
	size := func(half int) string { return fmt.Sprintf(`<w:sz w:val="%[1]d"/><w:szCs w:val="%[1]d"/>`, half) }
	paragraph("Normal", "Normal", "", "", "", "")
	paragraph("Title", "Title", "Normal", "Normal", `<w:keepNext/><w:spacing w:before="0" w:after="120" w:line="240" w:lineRule="auto"/>`, `<w:b/>`+size(48))
	paragraph("Subtitle", "Subtitle", "Normal", "Normal", `<w:spacing w:after="120"/>`, `<w:color w:val="595959"/>`+size(24))
	for i, half := range []int{34, 28, 25, 23, 22, 22} {
		text := `<w:b/>`
		if i >= 4 {
			text = `<w:b/><w:i/>`
		}
		paragraph(fmt.Sprintf("Heading%d", i+1), fmt.Sprintf("heading %d", i+1), "Normal", "Normal",
			fmt.Sprintf(`<w:keepNext/><w:keepLines/><w:spacing w:before="%d" w:after="80" w:line="240" w:lineRule="auto"/><w:outlineLvl w:val="%d"/>`, max(160, 360-40*i), i), text+size(half))
	}
	paragraph("ListParagraph", "List Paragraph", "Normal", "", `<w:spacing w:after="60"/>`, "")
	paragraph("Quote", "Quote", "Normal", "Normal", `<w:pBdr><w:left w:val="single" w:sz="18" w:space="10" w:color="BFBFBF"/></w:pBdr>`, `<w:color w:val="404040"/>`)
	paragraph("SourceCode", "Source Code", "Normal", "", `<w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/><w:spacing w:line="240" w:lineRule="auto"/>`, `<w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:noProof/>`+size(19))
	paragraph("TableText", "Table Text", "Normal", "", `<w:spacing w:before="40" w:after="40" w:line="240" w:lineRule="auto"/>`, "")
	paragraph("FootnoteText", "footnote text", "Normal", "", `<w:spacing w:after="0" w:line="240" w:lineRule="auto"/>`, size(18))
	b.WriteString(`<w:style w:type="character" w:default="1" w:styleId="DefaultParagraphFont"><w:name w:val="Default Paragraph Font"/><w:uiPriority w:val="1"/><w:semiHidden/></w:style>` +
		`<w:style w:type="character" w:styleId="Hyperlink"><w:name w:val="Hyperlink"/><w:rPr><w:color w:val="0563C1"/><w:u w:val="single"/></w:rPr></w:style>` +
		`<w:style w:type="character" w:styleId="CodeCharacter"><w:name w:val="Code Character"/><w:rPr><w:rFonts w:ascii="Consolas" w:hAnsi="Consolas" w:cs="Consolas"/><w:noProof/><w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/></w:rPr></w:style>` +
		`<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style>` +
		`<w:style w:type="table" w:default="1" w:styleId="TableNormal"><w:name w:val="Normal Table"/><w:uiPriority w:val="99"/><w:semiHidden/><w:tblPr><w:tblInd w:w="0" w:type="dxa"/><w:tblCellMar><w:top w:w="0" w:type="dxa"/><w:left w:w="108" w:type="dxa"/><w:bottom w:w="0" w:type="dxa"/><w:right w:w="108" w:type="dxa"/></w:tblCellMar></w:tblPr></w:style>` +
		`<w:style w:type="table" w:styleId="TableGrid"><w:name w:val="Table Grid"/><w:basedOn w:val="TableNormal"/><w:tblPr><w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(&b, `<w:%s w:val="single" w:sz="4" w:space="0" w:color="BFBFBF"/>`, side)
	}
	b.WriteString(`</w:tblBorders></w:tblPr></w:style></w:styles>`)
	return b.String()
}()

// numbered is a numbered list: the number it starts from and its level.
type numbered struct{ start, level int }

// listIndent is how far a level's text goes in, and hanging how far its
// mark stands before it.
func listIndent(level int) int { return 2 * step * (min(level, 8) + 1) }

const hanging = step

// numbering defines the bulleted list, 1, and each numbered one, from 2 on.
// Each has a definition of its own to count in: with a shared one and a new
// start in the list, as Word writes it, Word counts right and simpler
// readers (macOS's among them) go on from the list before. A nested list is
// numbered 1, 2, 3 as the source writes it.
func numbering(lists []numbered) string {
	var b, uses strings.Builder
	b.WriteString(`<w:numbering` + wordSpace + `>`)
	define := func(id int, format string, own numbered) {
		fmt.Fprintf(&b, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="hybridMultilevel"/>`, id)
		for level := range 9 {
			start, text := 1, fmt.Sprintf("%%%d.", level+1)
			if level == min(own.level, 8) {
				start = own.start
			}
			if format == "bullet" {
				text = []string{"\u2022", "\u25e6", "\u25aa"}[level%3]
			}
			fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="%d"/><w:numFmt w:val="%s"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="%d"/></w:pPr></w:lvl>`, level, start, format, text, listIndent(level), hanging)
		}
		b.WriteString(`</w:abstractNum>`)
		fmt.Fprintf(&uses, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, id+1, id)
	}
	define(0, "bullet", numbered{start: 1})
	for i, l := range lists {
		define(i+1, "decimal", l)
	}
	return b.String() + uses.String() + `</w:numbering>`
}
