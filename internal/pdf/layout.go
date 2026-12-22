package pdf

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A PDF says where each character is, not what a line or a column is. PDFium
// gives the characters in the page's own order with its guess at spaces and
// line ends; layout puts them back where they stand, so a table's row is a
// line and its columns line up, and prose in columns is read a column at a
// time.

// glyph is one character and its box, in points from the page's bottom left.
type glyph struct {
	text                     string
	left, right, bottom, top float64
	angle                    float64
}

// run is a stretch of text with no gap a column would leave.
type run struct {
	text                     strings.Builder
	runes                    int
	left, right, bottom, top float64
	turned                   bool // written at an angle: it has no row
}

func (r *run) add(g glyph) {
	if r.runes == 0 {
		r.left, r.right, r.bottom, r.top = g.left, g.right, g.bottom, g.top
	} else {
		r.left, r.right = min(r.left, g.left), max(r.right, g.right)
		r.bottom, r.top = min(r.bottom, g.bottom), max(r.top, g.top)
	}
	r.text.WriteString(g.text)
	r.runes++
}

func (r *run) height() float64 { return r.top - r.bottom }

const (
	maxPad     = 200 // the most columns a line is padded to
	columnGap  = 2.5 // a gap this many characters wide starts a new run
	proseRunes = 25  // a run this long is a line of prose, not a table's cell
)

// layout writes a page's characters as text.
func layout(glyphs []glyph) string {
	runs := runsOf(glyphs)
	if len(runs) == 0 {
		return ""
	}
	advance := advanceOf(runs)
	rows := rowsOf(runs)
	if columnsOfProse(rows) {
		// Side by side, two columns of prose are one line of nonsense: the
		// order the page was written in reads each column through.
		return inOrder(runs)
	}
	left := math.Inf(1)
	for _, r := range runs {
		if !r.turned {
			left = min(left, r.left)
		}
	}
	var b strings.Builder
	var above *row
	for i := range rows {
		row := &rows[i]
		if above != nil && above.bottom-row.top > 0.9*above.pitch {
			b.WriteByte('\n')
		}
		at := 0
		for j, r := range row.runs {
			column := 0
			if !r.turned && advance > 0 {
				column = min(maxPad, int(math.Round((r.left-left)/advance)))
			}
			if j > 0 {
				column = max(column, at+2)
			}
			for ; at < column; at++ {
				b.WriteByte(' ')
			}
			b.WriteString(r.text.String())
			at += r.runes
		}
		b.WriteByte('\n')
		above = row
	}
	return b.String()
}

// runsOf cuts the characters into runs: at PDFium's line ends, and where a
// line leaves a gap wider than words do.
func runsOf(glyphs []glyph) []*run {
	width := medianWidth(glyphs)
	var runs []*run
	line := func(gs []glyph) {
		rightToLeft, turned := false, false
		for _, g := range gs {
			r, _ := utf8.DecodeRuneInString(g.text)
			rightToLeft = rightToLeft || unicode.In(r, unicode.Hebrew, unicode.Arabic, unicode.Syriac)
			turned = turned || (!blank(g.text) && math.Abs(math.Remainder(g.angle, 2*math.Pi)) > 0.1)
		}
		var cur *run
		var last glyph
		space := false
		for _, g := range gs {
			if blank(g.text) {
				space = true
				continue
			}
			if cur != nil && !turned && !rightToLeft && (g.left-last.right > columnGap*width || g.right < last.left) {
				cur = nil
			}
			switch {
			case cur == nil:
				cur = &run{turned: turned}
				runs = append(runs, cur)
			case space:
				cur.text.WriteByte(' ')
				cur.runes++
			}
			cur.add(g)
			last, space = g, false
		}
	}
	from := 0
	for i := range glyphs {
		switch glyphs[i].text {
		case "\r", "\n":
			line(glyphs[from:i])
			from = i + 1
		case "\x02", "\ufffe", "\u00ad":
			// PDFium's marks for a hyphen that breaks a word at a line's end.
			glyphs[i].text = "-"
		default:
			if r, _ := utf8.DecodeRuneInString(glyphs[i].text); unicode.IsControl(r) && r != '\t' {
				glyphs[i].text = "" // a character that is only a control draws nothing
			}
		}
	}
	line(glyphs[from:])
	return runs
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }

func medianWidth(glyphs []glyph) float64 {
	var widths []float64
	for _, g := range glyphs {
		if w := g.right - g.left; w > 0 && !blank(g.text) {
			widths = append(widths, w)
		}
	}
	return median(widths)
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	slices.Sort(v)
	return v[len(v)/2]
}

// advanceOf is how wide a character of the page's text is with the space
// after it, which is what a column of the output stands for.
func advanceOf(runs []*run) float64 {
	width, runes := 0.0, 0
	for _, r := range runs {
		if !r.turned && r.runes >= 3 {
			width, runes = width+r.right-r.left, runes+r.runes
		}
	}
	if runes == 0 {
		return 0
	}
	return width / float64(runes)
}

// row is the runs that stand on one line of the page, from left to right.
type row struct {
	runs        []*run
	bottom, top float64
	pitch       float64 // the height of its text
}

// rowsOf gathers runs into rows, from the top of the page down. A run belongs
// to a row when half of the lower of the two is beside the other. One much
// taller than the page's text (a drop capital, a bracket over three lines)
// would join the rows it spans into one, so it goes with the row its foot is
// on, once those are known.
func rowsOf(runs []*run) []row {
	var heights []float64
	for _, r := range runs {
		if !r.turned {
			heights = append(heights, r.height())
		}
	}
	usual := median(heights)
	var plain, tall, turned []*run
	for _, r := range runs {
		switch {
		case r.turned:
			turned = append(turned, r)
		case r.height() > 2.2*usual:
			tall = append(tall, r)
		default:
			plain = append(plain, r)
		}
	}
	middle := func(r *run) float64 { return (r.top + r.bottom) / 2 }
	slices.SortStableFunc(plain, func(a, b *run) int { return cmp.Compare(middle(b), middle(a)) })
	var rows []row
	for _, r := range plain {
		if n := len(rows) - 1; n >= 0 {
			w := &rows[n]
			if min(w.top, r.top)-max(w.bottom, r.bottom) >= 0.5*min(w.top-w.bottom, r.height()) {
				w.runs, w.top, w.bottom = append(w.runs, r), max(w.top, r.top), min(w.bottom, r.bottom)
				continue
			}
		}
		rows = append(rows, row{runs: []*run{r}, top: r.top, bottom: r.bottom})
	}
	for _, r := range tall {
		foot, at := r.bottom+usual/2, -1
		for i := range rows {
			if rows[i].bottom <= foot && foot <= rows[i].top {
				at = i
			}
		}
		if at >= 0 {
			rows[at].runs = append(rows[at].runs, r)
			continue
		}
		rows = append(rows, row{runs: []*run{r}, top: r.top, bottom: r.bottom})
	}
	slices.SortStableFunc(rows, func(a, b row) int { return cmp.Compare(b.top+b.bottom, a.top+a.bottom) })
	for i := range rows {
		slices.SortStableFunc(rows[i].runs, func(a, b *run) int { return cmp.Compare(a.left, b.left) })
		rows[i].pitch = max(usual, rows[i].top-rows[i].bottom)
	}
	// What is written up the side of the page has no row; it comes last.
	for _, r := range turned {
		rows = append(rows, row{runs: []*run{r}, pitch: usual, top: math.Inf(-1), bottom: math.Inf(-1)})
	}
	return rows
}

// columnsOfProse reports whether the page is prose set in columns: two or
// more long runs beside each other on many of its rows. A table has short
// cells.
func columnsOfProse(rows []row) bool {
	beside := 0
	for _, r := range rows {
		long := 0
		for _, run := range r.runs {
			if run.runes >= proseRunes {
				long++
			}
		}
		if long >= 2 {
			beside++
		}
	}
	return beside >= 6 && 5*beside >= 2*len(rows)
}

// inOrder writes the runs in the order the page gives them, a line each, and
// runs that follow each other on one line together.
func inOrder(runs []*run) string {
	var b strings.Builder
	for i, r := range runs {
		if i > 0 {
			prev := runs[i-1]
			if !r.turned && !prev.turned && r.left >= prev.right && r.left-prev.right < 3*max(r.height(), prev.height()) &&
				min(prev.top, r.top)-max(prev.bottom, r.bottom) >= 0.5*min(prev.height(), r.height()) {
				b.WriteByte(' ')
			} else {
				b.WriteByte('\n')
			}
		}
		b.WriteString(r.text.String())
	}
	b.WriteByte('\n')
	return b.String()
}
