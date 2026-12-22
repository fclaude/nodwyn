package extract

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// docx reads word/document.xml as text a person would say it is: a heading
// marked as one, a list's items with their numbers, which Word works out and
// does not store as text, and a table's row on a line, its cells between
// tabs. Text struck by a tracked change is left out, as the document is with
// the changes accepted.
func docx(ctx context.Context, r *zip.Reader, out *writer) error {
	raw, err := readZip(r, "word/document.xml")
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("extract: no document in this .docx")
	}
	if err != nil {
		return err
	}
	styles, err := docxStyles(ctx, r)
	if err != nil {
		return err
	}
	lists, err := docxLists(ctx, r)
	if err != nil {
		return err
	}
	type paragraph struct {
		text        strings.Builder
		style       string
		list, level string
	}
	var open []*paragraph // a text box holds paragraphs inside one
	var row, cell []string
	tables, skipped := 0, 0
	inText := false
	end := func(p *paragraph) {
		text := p.text.String()
		s := styles[p.style]
		if p.list == "" {
			p.list, p.level = s.list, s.level
		}
		if strings.TrimSpace(text) != "" {
			if mark := lists.mark(p.list, p.level); mark != "" {
				text = mark + " " + text
			}
			if s.heading > 0 && tables == 0 {
				text = strings.Repeat("#", s.heading) + " " + strings.TrimLeft(text, " ")
			}
		}
		if tables > 0 {
			if text != "" {
				cell = append(cell, oneLine(text))
			}
			return
		}
		out.write(text + "\n")
	}
	err = walkXML(ctx, raw, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if skipped > 0 || name == "Fallback" || name == "moveFrom" || name == "del" {
				// A text box is written twice, for new programs and, under
				// Fallback, for old ones.
				skipped++
				return nil
			}
			var p *paragraph
			if len(open) > 0 {
				p = open[len(open)-1]
			}
			switch name {
			case "p":
				open = append(open, &paragraph{})
			case "tbl":
				tables++
			case "t":
				inText = true
			case "pStyle":
				if p != nil {
					p.style = attr(t, "val")
				}
			case "numId":
				if p != nil {
					p.list = attr(t, "val")
				}
			case "ilvl":
				if p != nil {
					p.level = attr(t, "val")
				}
			case "tab":
				// One in the paragraph's properties is a tab stop, not a tab.
				if p != nil && attr(t, "val") == "" {
					p.text.WriteByte('\t')
				}
			case "br", "cr":
				if p != nil {
					p.text.WriteByte('\n')
				}
			case "docPr":
				// A picture's description is what can be read of it.
				if about := attr(t, "descr"); p != nil && about != "" {
					p.text.WriteString("[picture: " + oneLine(about) + "]")
				}
			case "noBreakHyphen":
				if p != nil {
					p.text.WriteByte('-')
				}
			}
		case xml.EndElement:
			if skipped > 0 {
				skipped--
				return nil
			}
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if n := len(open); n > 0 {
					end(open[n-1])
					open = open[:n-1]
				}
			case "tc":
				if tables == 1 {
					row, cell = append(row, strings.Join(cell, " ")), nil
				}
			case "tr":
				if tables == 1 {
					out.write(strings.TrimRight(strings.Join(row, "\t"), "\t") + "\n")
					row = nil
				}
			case "tbl":
				if tables--; tables == 0 {
					out.write("\n")
				}
			}
		case xml.CharData:
			if inText && skipped == 0 && len(open) > 0 {
				open[len(open)-1].text.Write(t)
			}
		}
		if out.full {
			return errFull
		}
		return nil
	})
	return err
}

// docxStyle is what a paragraph's style says of it: which heading it is, and
// the list it numbers itself from.
type docxStyle struct {
	heading     int
	list, level string
}

// docxStyles reads the styles by their ids. A style's id is in the language
// of the Word that made it ("berschrift1", "Ttulo1"); its name is not.
func docxStyles(ctx context.Context, r *zip.Reader) (map[string]docxStyle, error) {
	styles := map[string]docxStyle{}
	for i := 1; i <= 6; i++ {
		styles[fmt.Sprintf("Heading%d", i)] = docxStyle{heading: i}
	}
	styles["Title"] = docxStyle{heading: 1}
	raw, err := readZip(r, "word/styles.xml")
	if errors.Is(err, os.ErrNotExist) {
		return styles, nil
	}
	if err != nil {
		return nil, err
	}
	id := ""
	var cur docxStyle
	return styles, walkXML(ctx, raw, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "style":
				id, cur = attr(t, "styleId"), docxStyle{}
			case "name":
				name := strings.ToLower(attr(t, "val"))
				if n, ok := strings.CutPrefix(name, "heading "); ok && len(n) == 1 && n[0] >= '1' && n[0] <= '6' {
					cur.heading = int(n[0] - '0')
				} else if name == "title" {
					cur.heading = 1
				}
			case "numId":
				cur.list = attr(t, "val")
			case "ilvl":
				cur.level = attr(t, "val")
			}
		case xml.EndElement:
			if t.Name.Local == "style" && id != "" {
				styles[id], id = cur, ""
			}
		}
		return nil
	})
}

// numbering is a document's lists: how each level writes its number, and
// what it has counted to.
type numbering struct {
	levels map[string]map[int]docxLevel // by the abstract list
	of     map[string]string            // a list's abstract list
	starts map[string]map[int]int       // the levels a list starts afresh
	counts map[string]*[9]int           // by the abstract list, or by the list when it starts afresh
}

type docxLevel struct {
	format, text string
	start        int
}

func docxLists(ctx context.Context, r *zip.Reader) (*numbering, error) {
	l := &numbering{levels: map[string]map[int]docxLevel{}, of: map[string]string{}, starts: map[string]map[int]int{}, counts: map[string]*[9]int{}}
	raw, err := readZip(r, "word/numbering.xml")
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	abstract, num, at := "", "", 0
	var level docxLevel
	return l, walkXML(ctx, raw, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "abstractNum":
				abstract = attr(t, "abstractNumId")
				l.levels[abstract] = map[int]docxLevel{}
			case "num":
				num = attr(t, "numId")
			case "abstractNumId":
				l.of[num] = attr(t, "val")
			case "lvl":
				at, _ = strconv.Atoi(attr(t, "ilvl"))
				level = docxLevel{start: 1}
			case "lvlOverride":
				at, _ = strconv.Atoi(attr(t, "ilvl"))
			case "startOverride":
				if num != "" {
					if l.starts[num] == nil {
						l.starts[num] = map[int]int{}
					}
					l.starts[num][at], _ = strconv.Atoi(attr(t, "val"))
				}
			case "start":
				level.start, _ = strconv.Atoi(attr(t, "val"))
			case "numFmt":
				level.format = attr(t, "val")
			case "lvlText":
				level.text = attr(t, "val")
			}
		case xml.EndElement:
			if t.Name.Local == "lvl" && abstract != "" && num == "" {
				l.levels[abstract][at] = level
			}
		}
		return nil
	})
}

// mark is what stands before the next item of a list at a level: "-", or
// its number as the list writes it ("3.", "2.1", "(b)"). "" is no list.
func (l *numbering) mark(list, level string) string {
	abstract, ok := l.of[list]
	if !ok {
		return ""
	}
	at, _ := strconv.Atoi(level)
	if at < 0 || at > 8 {
		return ""
	}
	levels := l.levels[abstract]
	how, ok := levels[at]
	if !ok || how.format == "bullet" {
		return strings.Repeat("  ", at) + "-"
	}
	if how.format == "none" {
		return ""
	}
	// Lists of one kind count on from each other, unless one starts afresh.
	count := "of " + abstract
	if l.starts[list] != nil {
		count = list
	}
	counts := l.counts[count]
	if counts == nil {
		counts = &[9]int{}
		l.counts[count] = counts
	}
	if counts[at] == 0 {
		counts[at] = how.start - 1
		if from, ok := l.starts[list][at]; ok {
			counts[at] = from - 1
		}
	}
	counts[at]++
	for i := at + 1; i < len(counts); i++ {
		counts[i] = 0
	}
	text := how.text
	for i := 0; i <= at; i++ {
		n := counts[i]
		if n == 0 {
			n = levels[i].start
		}
		text = strings.ReplaceAll(text, "%"+strconv.Itoa(i+1), numeral(levels[i].format, n))
	}
	return strings.Repeat("  ", at) + text
}

// numeral writes n as a list's format does; one it does not know is digits.
func numeral(format string, n int) string {
	switch {
	case n <= 0 || n > 3999:
	case format == "lowerLetter" || format == "upperLetter":
		// a to z, then aa, bb, ... as Word counts.
		s := strings.Repeat(string(rune('a'+(n-1)%26)), (n-1)/26+1)
		if format == "upperLetter" {
			s = strings.ToUpper(s)
		}
		return s
	case format == "lowerRoman" || format == "upperRoman":
		var b strings.Builder
		for _, r := range []struct {
			value int
			sign  string
		}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}} {
			for ; n >= r.value; n -= r.value {
				b.WriteString(r.sign)
			}
		}
		if format == "upperRoman" {
			return strings.ToUpper(b.String())
		}
		return b.String()
	}
	return strconv.Itoa(n)
}
