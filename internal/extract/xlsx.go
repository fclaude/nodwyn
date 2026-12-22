package extract

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

// maxColumns is a spreadsheet's widest row, column XFD: a reference past it
// is no spreadsheet's, and following one would pad a row with millions of
// empty fields or overflow the column number.
const maxColumns = 16384

// cellColumn is the zero-based column of a cell reference such as "C12",
// and false when it has none or names a column past XFD.
func cellColumn(ref string) (int, bool) {
	col, n := 0, 0
	for _, c := range ref {
		if c < 'A' || c > 'Z' {
			break
		}
		if col, n = col*26+int(c-'A')+1, n+1; col > maxColumns {
			return 0, false
		}
	}
	return col - 1, n > 0
}

// xlsx reads each sheet as tab-separated rows. A row is given with its
// number and its cells in their columns, empty ones as empty fields, since a
// spreadsheet does not store them; a row with no cell holding anything is
// left out, its number a gap.
func xlsx(ctx context.Context, r *zip.Reader, out *writer) (int, error) {
	sheets, err := eachRow(ctx, r, func(sheet string) error {
		if out.b.Len() > 0 {
			out.write("\n")
		}
		out.write("## " + sheet + "\n")
		return nil
	}, func(number int, cells []string) error {
		out.write(strconv.Itoa(number) + ": " + strings.Join(cells, "\t") + "\n")
		if out.full {
			return errFull
		}
		return nil
	})
	out.write("\n")
	return sheets, err
}

// Sheet is a sheet of a spreadsheet as rows, for showing as a table.
type Sheet struct {
	Name string `json:"name"`
	Rows []Row  `json:"rows"`
}

// Row is a row that holds anything: its number and its cells from column A.
type Row struct {
	Number int      `json:"number"`
	Cells  []string `json:"cells"`
}

// What one row and one cell of a table show, and how many rows there are.
const (
	maxTableRows    = 1000
	maxTableColumns = 50
	maxTableCell    = 300
)

// Sheets reads the spreadsheet in raw as tables of at most limit bytes and a
// thousand rows, and reports whether there is more. Each cell is what clean
// makes of it, before it is cut short: a key cut in two is not known for one.
func Sheets(ctx context.Context, raw []byte, limit int, clean func(string) string) ([]Sheet, Result, bool, error) {
	ctx = until{ctx, time.Now().Add(officeTime)}
	r, err := openZip(raw)
	if err != nil {
		return nil, Result{}, false, err
	}
	var sheets []Sheet
	rows, size, cut := 0, 0, false
	total, err := eachRow(ctx, r, func(name string) error {
		if size += len(name) + 40; size > limit {
			return errFull // sheets with nothing in them take room too
		}
		sheets = append(sheets, Sheet{Name: name, Rows: []Row{}})
		return nil
	}, func(number int, cells []string) error {
		if len(cells) > maxTableColumns {
			cells, cut = cells[:maxTableColumns], true
		}
		row := Row{Number: number, Cells: make([]string, len(cells))}
		size += 30
		for i, c := range cells {
			if c = clean(c); len(c) > maxTableCell {
				c = strings.ToValidUTF8(c[:maxTableCell], "") + "…"
			}
			row.Cells[i] = c
			size += len(c) + 8
		}
		if rows++; rows > maxTableRows || size > limit {
			return errFull
		}
		last := &sheets[len(sheets)-1]
		last.Rows = append(last.Rows, row)
		return nil
	})
	if errors.Is(err, errFull) {
		err, cut = nil, true
	}
	return sheets, Result{Type: "xlsx", Pages: total}, cut, err
}

// eachRow calls sheet with each sheet's name and row with each of its rows
// that holds anything, and returns how many sheets there are. A cell is what
// a person sees in it, as far as its value says: a string, a number, a date
// where its format is one. A formula is not worked out and not shown; the
// value the program that wrote the file last gave it is.
func eachRow(ctx context.Context, r *zip.Reader, sheet func(name string) error, row func(number int, cells []string) error) (int, error) {
	shared, err := sharedStrings(ctx, r)
	if err != nil {
		return 0, err
	}
	dates, err := dateStyles(ctx, r)
	if err != nil {
		return 0, err
	}
	// The sheets in the workbook's order and under the names it gives them,
	// not in the order of the files' numbers, which are the order they were
	// made in.
	sheets, err := orderedParts(ctx, r, "xl/workbook.xml", "xl/_rels/workbook.xml.rels", "sheet")
	if err != nil {
		return 0, err
	}
	if len(sheets) == 0 {
		for i, name := range numbered(r, "xl/worksheets/sheet", ".xml") {
			sheets = append(sheets, part{name: fmt.Sprintf("Sheet %d", i+1), path: name})
		}
	}
	for _, s := range sheets {
		raw, err := readZip(r, s.path)
		if err != nil {
			continue
		}
		if err := sheet(oneLine(s.name)); err != nil {
			return len(sheets), err
		}
		if err := sheetRows(ctx, raw, shared, dates, row); err != nil {
			return len(sheets), err
		}
	}
	return len(sheets), nil
}

// oneLine keeps a cell or a sheet's name on its line and in its column.
func oneLine(s string) string {
	return strings.NewReplacer("\t", " ", "\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

func sheetRows(ctx context.Context, raw []byte, shared []string, dates dateFormats, emit func(number int, cells []string) error) error {
	var row []string
	var kind string
	var value strings.Builder
	style, number, column := 0, 0, 0
	inValue := false
	return walkXML(ctx, raw, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "row":
				row = row[:0]
				number++
				if n, err := strconv.Atoi(attr(t, "r")); err == nil {
					number = n
				}
				column = 0
			case "c":
				value.Reset()
				kind = attr(t, "t")
				style, _ = strconv.Atoi(attr(t, "s"))
				if col, ok := cellColumn(attr(t, "r")); ok {
					column = col
				}
			case "v", "t":
				inValue = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v", "t":
				inValue = false
			case "c":
				if column >= maxColumns {
					break // no spreadsheet has one there
				}
				for len(row) <= column {
					row = append(row, "")
				}
				row[column] = oneLine(shown(kind, value.String(), style, shared, dates))
				column++
			case "row":
				last := len(row)
				for last > 0 && row[last-1] == "" {
					last--
				}
				if last > 0 {
					return emit(number, row[:last])
				}
			}
		case xml.CharData:
			if inValue {
				value.Write(t)
			}
		}
		return nil
	})
}

// shown is a cell's value as a person sees it.
func shown(kind, value string, style int, shared []string, dates dateFormats) string {
	switch kind {
	case "s":
		if n, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && n >= 0 && n < len(shared) {
			return shared[n]
		}
	case "b":
		if value == "1" {
			return "TRUE"
		}
		return "FALSE"
	case "", "n":
		if style >= 0 && style < len(dates.style) && dates.style[style] {
			if n, err := strconv.ParseFloat(value, 64); err == nil {
				if s, ok := dates.date(n); ok {
					return s
				}
			}
		}
	}
	return value
}

func sharedStrings(ctx context.Context, r *zip.Reader) ([]string, error) {
	raw, err := readZip(r, "xl/sharedStrings.xml")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var shared []string
	var cur strings.Builder
	inSI, inT, spoken := false, false, false
	err = walkXML(ctx, raw, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "rPh": // how a Japanese word is said, beside the word
				spoken = true
			case "t":
				inT = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "si":
				inSI = false
				shared = append(shared, cur.String())
			case "rPh":
				spoken = false
			case "t":
				inT = false
			}
		case xml.CharData:
			if inSI && inT && !spoken {
				cur.Write(t)
			}
		}
		return nil
	})
	return shared, err
}

// dateFormats says which cell styles are dates. A spreadsheet stores a date
// as a number of days, and only its cell's format says that it is one:
// without it, an invoice's date reads as 46012.
type dateFormats struct {
	style []bool // by the style number a cell names
	from  time.Time
}

func dateStyles(ctx context.Context, r *zip.Reader) (dateFormats, error) {
	d := dateFormats{from: time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)}
	if raw, err := readZip(r, "xl/workbook.xml"); err == nil {
		err := walkXML(ctx, raw, func(tok xml.Token) error {
			if t, ok := tok.(xml.StartElement); ok && t.Name.Local == "workbookPr" {
				if v := attr(t, "date1904"); v == "1" || v == "true" {
					d.from = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
				}
			}
			return nil
		})
		if err != nil {
			return d, err
		}
	}
	raw, err := readZip(r, "xl/styles.xml")
	if errors.Is(err, os.ErrNotExist) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	own := map[int]bool{}
	inCells := false
	err = walkXML(ctx, raw, func(tok xml.Token) error {
		switch t := tok.(type) {
		case xml.StartElement:
			id, _ := strconv.Atoi(attr(t, "numFmtId"))
			switch t.Name.Local {
			case "numFmt":
				own[id] = dateFormat(attr(t, "formatCode"))
			case "cellXfs":
				inCells = true
			case "xf":
				if inCells {
					builtIn := id >= 14 && id <= 22 || id >= 27 && id <= 36 || id >= 45 && id <= 47 || id >= 50 && id <= 58
					d.style = append(d.style, own[id] || builtIn)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "cellXfs" {
				inCells = false
			}
		}
		return nil
	})
	return d, err
}

// dateFormat reports whether a number format shows a date or a time: it has
// a letter of one outside quotes, brackets and escapes.
func dateFormat(code string) bool {
	quoted, bracket := false, false
	for i := 0; i < len(code); i++ {
		switch c := code[i]; {
		case quoted:
			quoted = c != '"'
		case bracket:
			bracket = c != ']'
		case c == '"':
			quoted = true
		case c == '[':
			// [h] and [mm] count hours and minutes past a day; [Red] and
			// [$-409] are a colour and a language.
			if i+1 < len(code) && strings.ContainsRune("hmsHMS", rune(code[i+1])) {
				return true
			}
			bracket = true
		case c == '\\' || c == '_' || c == '*':
			i++
		case strings.ContainsRune("ymdhsYMDHS", rune(c)):
			return true
		}
	}
	return false
}

// date writes a number of days as the date it is, with the time when it has
// one, and one of less than a day as a time.
func (d dateFormats) date(n float64) (string, bool) {
	if math.IsNaN(n) || n < 0 || n > 2958466 { // the end of the year 9999
		return "", false
	}
	days, part := math.Modf(n)
	at := d.from.AddDate(0, 0, int(days)).Add(time.Duration(math.Round(part*86400)) * time.Second)
	switch {
	case n < 1:
		return at.Format("15:04:05"), true
	case at.Hour() == 0 && at.Minute() == 0 && at.Second() == 0:
		return at.Format("2006-01-02"), true
	}
	return at.Format("2006-01-02 15:04:05"), true
}
