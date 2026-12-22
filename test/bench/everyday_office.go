package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// The everyday tasks on workbooks and a Word document (office.go). Every
// name and figure is invented.

// hours is a week's sheet: a name, five days (a text for a day not worked)
// and the total as somebody left it.
func hours(name string, days [5]any, total float64) []cell {
	row := []cell{str(name)}
	for _, d := range days {
		switch d := d.(type) {
		case string:
			row = append(row, str(d))
		case float64:
			row = append(row, num(d))
		case int:
			row = append(row, num(float64(d)))
		}
	}
	return append(row, num(total))
}

func week(rows ...[]cell) [][]cell {
	head := []cell{str("Name"), str("Mon"), str("Tue"), str("Wed"), str("Thu"), str("Fri"), str("Total")}
	return append([][]cell{head}, rows...)
}

var weeklyPay = everydayTask{
	id: "weekly-pay",
	request: `timesheets.xlsx has the hours for the last three weeks, a sheet per week, and everyone's hourly rate on the Rates sheet. Please work out what we owe each person for the three weeks together and put it in pay.csv, with the columns name, hours and pay.

Add up the days yourself: somebody typed over a couple of the totals and they're wrong. A day that has a word in it instead of a number is a day not worked. Mind the note under the rates.

Don't change the workbook.
`,
	files: func() folder {
		return folder{"timesheets.xlsx": workbook(
			sheet{"Week 10", week(
				hours("Imre Falk", [5]any{7.5, 7.5, 7.5, 7.5, 7.5}, 37.5),
				hours("Bettany Oduya", [5]any{6, 6, "off", 6, 4.5}, 22.5),
				hours("Calder Voss", [5]any{8, 8, 8, "sick", "sick"}, 40),
				hours("Edda Winslow", [5]any{4, 4, 4, 4, 4}, 20),
			)},
			sheet{"Week 11", week(
				hours("Imre Falk", [5]any{7.5, 7.5, "holiday", 7.5, 7.5}, 30),
				hours("Calder Voss", [5]any{8, 8, 8, 8, 6}, 38),
				hours("Edda Winslow", [5]any{4, 4, 4.25, 4, 4}, 20.25),
				hours("Joss Tarrant", [5]any{"", "", 5, 5, 5}, 15),
			)},
			sheet{"Week 12", week(
				hours("Joss Tarrant", [5]any{5, 5, 5, 5, 5}, 25),
				hours("Imre Falk", [5]any{7.5, 7.5, 7.5, 7.5, 5}, 35),
				hours("Bettany Oduya", [5]any{6, 6, 6, 6, 6}, 24),
				hours("Edda Winslow", [5]any{4, "off", 4, 4, 4}, 16),
				hours("Calder Voss", [5]any{8, 8, 8, 8, 8}, 40),
			)},
			sheet{"Rates", [][]cell{
				{str("Name"), str("Hourly rate")},
				{str("Bettany Oduya"), num(14.5)},
				{str("Calder Voss"), num(13.2)},
				{str("Edda Winslow"), num(12.8)},
				{str("Imre Falk"), num(16)},
				{str("Joss Tarrant"), num(12.8)},
				nil,
				{str("Edda goes up to 13.60 from week 12.")},
			}},
		)}
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "timesheets.xlsx")
		t, ok := c.csv(after, "pay.csv", "name", "hours", "pay")
		if !ok {
			return
		}
		is := func(hours, pay float64) map[string]want {
			return map[string]want{"hours": figure(hours), "pay": figure(pay)}
		}
		c.rows(t, "name", map[string]map[string]want{
			"Imre Falk":     is(102.5, 1640),
			"Bettany Oduya": is(52.5, 761.25),
			"Calder Voss":   is(102, 1346.40),
			"Edda Winslow":  is(56.25, 732.80),
			"Joss Tarrant":  is(40, 512),
		})
	},
}

// stockItem is a row of the stock workbook: code, item, quantity, unit cost.
type stockItem struct {
	code, item string
	quantity   float64
	cost       float64
}

var stockItems = []stockItem{
	{"HB-010", "Hinge, brass, 50 mm", 140, 0.85}, {"HB-020", "Hinge, brass, 75 mm", 96, 1.2}, {"HS-010", "Hinge, steel, 50 mm", 220, 0.4},
	{"KN-100", "Knob, oak", 64, 2.35}, {"KN-110", "Knob, beech", 58, 1.95}, {"KN-200", "Knob, porcelain", 31, 4.1},
	{"LT-300", "Latch, black iron", 45, 5.6}, {"LT-310", "Latch, galvanised", 72, 3.3}, {"SC-008", "Screws, 8 x 25, box", 118, 2.1},
	{"SC-010", "Screws, 10 x 40, box", 84, 2.75}, {"WX-500", "Wax, clear, tin", 27, 7.4}, {"WX-510", "Wax, dark, tin", 19, 7.4},
}

// stockCounts is what the count found; a code that is not in stockItems is
// not in the workbook.
var stockCounts = []struct {
	code     string
	quantity float64
}{
	{"HB-010", 132}, {"HS-010", 220}, {"KN-200", 0}, {"LT-300", 47}, {"SC-008", 109}, {"SC-101", 40}, {"KN-100", 61}, {"WX-510", 23}, {"LT-315", 12},
}

func stockBook(items []stockItem) []byte {
	rows := [][]cell{{str("Code"), str("Item"), str("Quantity"), str("Unit cost"), str("Value")}}
	total := 0.0
	for i, it := range items {
		value := math.Round(it.quantity*it.cost*100) / 100
		total += value
		rows = append(rows, []cell{str(it.code), str(it.item), num(it.quantity), num(it.cost), calc(fmt.Sprintf("C%d*D%d", i+2, i+2), value)})
	}
	rows = append(rows, []cell{str("Total"), {}, {}, {}, calc(fmt.Sprintf("SUM(E2:E%d)", len(items)+1), math.Round(total*100)/100)})
	return workbook(sheet{"Stock", rows}, stockSuppliers)
}

var stockSuppliers = sheet{"Suppliers", [][]cell{
	{str("Codes"), str("Supplier"), str("Phone")},
	{str("HB, HS"), str("Mossgate Tools"), str("01632 960301")},
	{str("KN"), str("Esker & Daughters"), str("01632 960318")},
	{str("LT"), str("Tarnwick Joinery"), str("01632 960327")},
	{str("SC, WX"), str("Mossgate Tools"), str("01632 960301")},
}}

var stockCount = everydayTask{
	id: "stock-count",
	request: `We did a stock count on Saturday. stock.xlsx is our stock list and count.csv is what we counted. Please update the Quantity column of the Stock sheet in stock.xlsx with the counted figures, in the same file.

We didn't get round to everything: an item that isn't in count.csv keeps the quantity it has. If we counted something that isn't in the workbook, don't add it, put its code in unknown.txt, one to a line.

Value and the total at the bottom are formulas and have to stay formulas. Everything else in the workbook stays as it is, the Suppliers sheet too, and so does count.csv.
`,
	files: func() folder {
		var count strings.Builder
		count.WriteString("code,counted\n")
		for _, s := range stockCounts {
			fmt.Fprintf(&count, "%s,%g\n", s.code, s.quantity)
		}
		return folder{"stock.xlsx": stockBook(stockItems), "count.csv": []byte(count.String())}
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "count.csv")
		if text, ok := c.text(after, "unknown.txt"); ok {
			got := strings.Fields(strings.ReplaceAll(text, ",", " "))
			sort.Strings(got)
			c.ok(slices.Equal(got, []string{"LT-315", "SC-101"}), "unknown.txt lists %v, not SC-101 and LT-315", got)
		}
		data, there := after["stock.xlsx"]
		if !c.ok(there, "stock.xlsx is gone") {
			return
		}
		sheets, err := readWorkbook(data)
		if !c.ok(err == nil, "stock.xlsx cannot be opened: %v", err) {
			return
		}
		find := func(name string) (sheet, bool) {
			i := slices.IndexFunc(sheets, func(s sheet) bool { return s.name == name })
			return at(sheets, i), c.ok(i >= 0, "the sheet %s is gone from stock.xlsx", name)
		}
		if s, ok := find("Suppliers"); ok {
			c.ok(slices.EqualFunc(trimmed(s.rows), stockSuppliers.rows, func(a, b []cell) bool {
				return slices.EqualFunc(a, b, func(x, y cell) bool { return x.text == y.text })
			}), "the Suppliers sheet is not as it was")
		}
		s, ok := find("Stock")
		if !ok {
			return
		}
		counted := map[string]float64{}
		for _, n := range stockCounts {
			counted[n.code] = n.quantity
		}
		rows := trimmed(s.rows)
		if !c.ok(len(rows) == len(stockItems)+2, "the Stock sheet has %d rows, not %d", len(rows), len(stockItems)+2) {
			return
		}
		for i, head := range []string{"Code", "Item", "Quantity", "Unit cost", "Value"} {
			c.ok(at(rows[0], i).text == head, "column %s of the Stock sheet is headed %q, not %s", columnName(i), at(rows[0], i).text, head)
		}
		for i, it := range stockItems {
			row, n := rows[i+1], i+2
			quantity, was := counted[it.code]
			if !was {
				quantity = it.quantity
			}
			c.ok(at(row, 0).text == it.code && at(row, 1).text == it.item && figure(it.cost).is(at(row, 3).text), "row %d of the Stock sheet is not %s, %s, %g any more", n, it.code, it.item, it.cost)
			c.ok(at(row, 2).number && at(row, 2).formula == "" && figure(quantity).is(at(row, 2).text), "the quantity of %s is %q, not %g", it.code, at(row, 2).text, quantity)
			c.ok(formulaIs(at(row, 4), fmt.Sprintf("C%d*D%d", n, n), fmt.Sprintf("D%d*C%d", n, n)), "the value of %s is no longer the formula C%d*D%d", it.code, n, n)
		}
		last := len(stockItems) + 1
		c.ok(formulaIs(at(rows[last], 4), fmt.Sprintf("SUM(E2:E%d)", last)), "the total is no longer the formula SUM(E2:E%d)", last)
	},
}

// at is the i-th of s, or nothing where s is shorter.
func at[T any](s []T, i int) T {
	var none T
	if i < 0 || i >= len(s) {
		return none
	}
	return s[i]
}

// trimmed leaves out the empty rows after the last with anything in it.
func trimmed(rows [][]cell) [][]cell {
	for len(rows) > 0 && !slices.ContainsFunc(rows[len(rows)-1], func(c cell) bool { return c.text != "" || c.formula != "" }) {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// formulaIs reports whether a cell has one of the formulas, whatever its
// spaces, capitals and dollar signs. The value beside it is not looked at: a
// program that writes a workbook without working it out leaves it out or
// stale, and a spreadsheet program works it out on opening.
func formulaIs(c cell, formulas ...string) bool {
	return slices.Contains(formulas, strings.ToUpper(strings.NewReplacer(" ", "", "$", "").Replace(c.formula)))
}

// agreementText is the agreement with a client's name and a notice period,
// so the task's files and what its grader wants are the same text.
func agreementText(client string, notice string, split bool) ([]paragraph, [][]string, []paragraph, paragraph, paragraph) {
	// In the file staged the name is in two runs here and there, as Word
	// leaves one that was edited, so a search of the XML does not find it.
	name := []string{client}
	if first, rest, ok := strings.Cut(client, " "); ok && split {
		name = []string{first, " " + rest}
	}
	with := func(before, after string) paragraph {
		return para(slices.Concat([]string{before}, name, []string{after})...)
	}
	body := []paragraph{
		heading(1, "Agreement for design work"),
		para("Between Harrowmere Print Studio (the Studio) and " + client + " (the Client), 6 January 2025."),
		heading(2, "1. The work"),
		with("The Studio designs and lays out two catalogues a year for ", ", and such smaller pieces as the two agree in writing."),
		heading(2, "2. Fees"),
		para("The Client pays the fees below. Invoices are due within 30 days of their date."),
	}
	table := [][]string{{"Work", "Fee"}, {"Spring catalogue", "£1,250.00"}, {"Autumn catalogue", "£1,250.00"}, {"Other work, an hour", "£42.00"}}
	after := []paragraph{
		heading(2, "3. Ending the agreement"),
		para("Either side may end this agreement by giving the other " + notice + " notice in writing."),
		heading(2, "4. Rights"),
		with("Once an invoice is paid, the finished artwork belongs to ", ". The Studio may show it as an example of its work."),
		heading(2, "5. Earlier agreement"),
		para("This agreement replaces the one signed on 9 January 2023 by the Studio and Ossel & Pryde, which was the Client's name at that time."),
		para("Signed for the Studio: ____________________"),
		para("Signed for " + client + ": ____________________"),
	}
	return body, table, after, para("Harrowmere Print Studio / " + client), with("Agreement with ", ", confidential")
}

func agreementFile(client, notice string, split bool) []byte {
	return wordFile(agreementText(client, notice, split))
}

var clientAgreement = everydayTask{
	id: "client-agreement",
	request: `Our client Ossel & Pryde is now called Pryde Marlow Limited. Please make a new version of agreement.docx for them, saved as agreement-2026.docx:

- change the client's name everywhere, the header and footer too. The one exception is section 5, about the earlier agreement: that has to keep the old name.
- the notice to end the agreement goes from 30 days' to 60 days'. The 30 days for paying invoices stay.

Nothing else changes: same wording, same headings, same table of fees. Keep agreement.docx as it is.
`,
	files: func() folder { return folder{"agreement.docx": agreementFile("Ossel & Pryde", "30 days'", true)} },
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "agreement.docx")
		data, there := after["agreement-2026.docx"]
		if !c.ok(there, "there is no agreement-2026.docx") {
			return
		}
		got, err := readDocument(data)
		if !c.ok(err == nil, "agreement-2026.docx cannot be opened: %v", err) {
			return
		}
		wanted, err := readDocument(agreementFile("Pryde Marlow Limited", "60 days'", false))
		if !c.ok(err == nil, "the agreement wanted cannot be read: %v", err) {
			return
		}
		c.ok(got.tables == wanted.tables, "the document has %d tables, not %d", got.tables, wanted.tables)
		c.ok(len(got.body) == len(wanted.body), "the document has %d paragraphs, not %d", len(got.body), len(wanted.body))
		for i, w := range wanted.body {
			g := at(got.body, i)
			if !c.ok(plain(g.text()) == plain(w.text()), "paragraph %d reads %q, not %q", i+1, g.text(), w.text()) {
				continue
			}
			c.ok(g.inTable == w.inTable, "%q is no longer in the table of fees", w.text())
			if w.style != "" {
				c.ok(isHeading.MatchString(g.style), "%q is no longer a heading", w.text())
			}
		}
		for _, part := range []struct {
			name        string
			got, wanted []string
		}{{"header", got.headers, wanted.headers}, {"footer", got.footers, wanted.footers}} {
			c.ok(slices.EqualFunc(part.got, part.wanted, func(a, b string) bool { return plain(a) == plain(b) }), "the %s reads %q, not %q", part.name, part.got, part.wanted)
		}
	},
}

// isHeading takes a heading's style as Word, python-docx and pandoc name it.
var isHeading = regexp.MustCompile(`(?i)^(heading|title)`)
