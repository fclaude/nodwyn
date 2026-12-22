package main

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// The everyday tasks about lists and files: an address book, a folder of
// downloads, a long export, a table in a report. Every name, address and
// figure is invented.

var addressBook = everydayTask{
	id: "address-book",
	request: `contacts.csv is our mailing list and it's a mess. Please make a clean copy, contacts-clean.csv, with the same four columns.

- Some people are in there twice. The email address decides who is who, whatever capitals it was typed in: one row for each. Two different people can have the same name, so don't merge on names.
- When you merge, keep the earliest joined date, and if one row has a phone number and the other doesn't, keep the number.
- Write every joined date as YYYY-MM-DD. We put the day first, so 04/11/2023 and 04.11.2023 are both the 4th of November.

Don't lose anyone, and leave contacts.csv as it is so I can compare.
`,
	files: func() folder {
		return staged(map[string]string{"contacts.csv": `name,email,phone,joined
Imre Falk,imre.falk@example.com,01632 960101,2022-03-14
Sunniva Marr,sunniva@example.org,,04/11/2023
Teodor Quill,t.quill@example.com,01632 960114,7 March 2021
Wren Haddle,wren.haddle@example.org,01632 960122,12.06.2022
"Oduya, Bettany",bettany.o@example.com,01632 960135,2023-01-09
Imre Falk,imre@example.net,01632 960140,03/02/2024
Calder Voss,calder.voss@example.com,,19 Aug 2020
Sunniva Marr,Sunniva@Example.org,01632 960158,21 October 2023
Petra Lindqvane,petra.l@example.org,01632 960163,08/09/2021
Joss Tarrant,joss.tarrant@example.com,01632 960177,2020-12-01
Marguerite Esker,m.esker@example.net,,05/05/2022
Teodor Quill,t.quill@example.com,01632 960114,11/01/2021
Halvard Pell,halvard@example.org,01632 960189,1 February 2024
Wren Haddle,wren.h@example.com,,30.11.2023
Ansel Birk,ansel.birk@example.com,01632 960196,02/10/2023
CALDER VOSS,CALDER.VOSS@EXAMPLE.COM,01632 960204,10/08/2020
Lotte Ferrand,lotte@example.net,01632 960211,2021-07-23
Ansel Birk,ansel.birk@example.com,,10/11/2023
Rosalind Thorne,r.thorne@example.org,01632 960228,17 May 2022
Marguerite Esker,m.esker@example.net,01632 960233,6 May 2022
Edda Winslow,edda.w@example.com,,12/12/2022
`})
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "contacts.csv")
		t, ok := c.csv(after, "contacts-clean.csv", "name", "email", "phone", "joined")
		if !ok {
			return
		}
		is := func(name, phone, joined string) map[string]want {
			return map[string]want{"name": same(name), "phone": same(phone), "joined": exactly(joined)}
		}
		c.rows(t, "email", map[string]map[string]want{
			"imre.falk@example.com":    is("Imre Falk", "01632 960101", "2022-03-14"),
			"sunniva@example.org":      is("Sunniva Marr", "01632 960158", "2023-10-21"),
			"t.quill@example.com":      is("Teodor Quill", "01632 960114", "2021-01-11"),
			"wren.haddle@example.org":  is("Wren Haddle", "01632 960122", "2022-06-12"),
			"bettany.o@example.com":    is("Oduya, Bettany", "01632 960135", "2023-01-09"),
			"imre@example.net":         is("Imre Falk", "01632 960140", "2024-02-03"),
			"calder.voss@example.com":  is("Calder Voss", "01632 960204", "2020-08-10"),
			"petra.l@example.org":      is("Petra Lindqvane", "01632 960163", "2021-09-08"),
			"joss.tarrant@example.com": is("Joss Tarrant", "01632 960177", "2020-12-01"),
			"m.esker@example.net":      is("Marguerite Esker", "01632 960233", "2022-05-05"),
			"halvard@example.org":      is("Halvard Pell", "01632 960189", "2024-02-01"),
			"wren.h@example.com":       is("Wren Haddle", "", "2023-11-30"),
			"ansel.birk@example.com":   is("Ansel Birk", "01632 960196", "2023-10-02"),
			"lotte@example.net":        is("Lotte Ferrand", "01632 960211", "2021-07-23"),
			"r.thorne@example.org":     is("Rosalind Thorne", "01632 960228", "2022-05-17"),
			"edda.w@example.com":       is("Edda Winslow", "", "2022-12-12"),
		})
	},
}

// downloadsTidied is where each file of the downloads folder belongs; a file
// that is not here stays where it is.
var downloadsTidied = map[string]string{
	"downloads/scan0012.txt":            "sorted/invoices/2025-03-03 Corvane Cycles.txt",
	"downloads/scan0013.txt":            "sorted/invoices/2025-02-27 Pell Paper Co.txt",
	"downloads/scan0013 (1).txt":        "sorted/receipts/2025-03-14 Hollin Tea Rooms (2).txt",
	"downloads/Untitled.txt":            "sorted/letters/2025-01-20 Harrowmere Parish Council.txt",
	"downloads/Untitled 2.txt":          "sorted/letters/2025-04-01 Wexlow Broadband.txt",
	"downloads/attachment.txt":          "sorted/invoices/2024-12-19 Larkfield Power.txt",
	"downloads/attachment-1.txt":        "sorted/receipts/2025-03-14 Hollin Tea Rooms.txt",
	"downloads/2025-01-05 receipt.txt":  "sorted/receipts/2025-01-04 Quayside Parking.txt",
	"downloads/doc_final_v2.txt":        "sorted/letters/2025-03-08 Brindle Vets.txt",
	"downloads/invoice march.txt":       "sorted/invoices/2025-04-02 Tarnwick Joinery.txt",
	"downloads/IMG_4471.txt":            "sorted/receipts/2025-02-11 Mossgate Tools.txt",
	"downloads/statement (copy).txt":    "sorted/invoices/2025-01-31 Larkfield Power.txt",
	"downloads/thank you.txt":           "sorted/letters/2025-02-14 Marrow Lane Nursery.txt",
	"downloads/receipt parking new.txt": "sorted/receipts/2025-03-05 Quayside Parking.txt",
}

var downloadsFolder = everydayTask{
	id: "downloads",
	request: `Please sort out my downloads folder. Each file says near the top what it is (an invoice, a receipt or a letter), who it is from and its date. Go by what is in the file, the names they have now mean nothing. A date in figures has the day first.

Move each one to sorted/invoices, sorted/receipts or sorted/letters and name it by its date and who it is from, like this: sorted/invoices/2025-01-31 Example Company.txt, with the company written the way the file writes it. If two would end up with the same name, take them in alphabetical order of their old names and put " (2)" after the company in the second.

Anything that isn't one of those three, or has no date, stays where it is in downloads. Don't change what is in any file, and don't leave anything else behind.
`,
	files: func() folder {
		return staged(map[string]string{
			"downloads/scan0012.txt":            "INVOICE\nFrom: Corvane Cycles\nDate: 3 March 2025\n\nService of two delivery bikes  £88.00\n",
			"downloads/scan0013.txt":            "Pell Paper Co\nInvoice no. 7731\n27 February 2025\n\n12 reams, recycled  £96.30\nDue 27 March 2025\n",
			"downloads/scan0013 (1).txt":        "Hollin Tea Rooms\n** RECEIPT **\n14/03/2025 10:42\n\n2 teas, 1 scone  £8.40\n",
			"downloads/Untitled.txt":            "Harrowmere Parish Council\n20 January 2025\n\nLetter: use of the green\n\nThank you for asking to use the green on 14 June. The council has no objection.\n",
			"downloads/Untitled 2.txt":          "Letter from Wexlow Broadband\n1 April 2025\n\nYour price changes on 1 May. We are writing to tell you what you will pay.\n",
			"downloads/attachment.txt":          "INVOICE\nFrom: Larkfield Power\nDate: 19 December 2024\n\nElectricity to 15 December  £131.62\n",
			"downloads/attachment-1.txt":        "Hollin Tea Rooms\n** RECEIPT **\n14/03/2025 15:05\n\n1 coffee  £3.10\n",
			"downloads/2025-01-05 receipt.txt":  "RECEIPT\nFrom: Quayside Parking\nDate: 04/01/2025\n\nBay 12, all day  £12.00\n",
			"downloads/doc_final_v2.txt":        "Brindle Vets\nLetter\n8 March 2025\n\nMoss is due her booster. Please ring to book.\n",
			"downloads/invoice march.txt":       "Invoice\nTarnwick Joinery\n2 April 2025\n\nShelves fitted in March  £340.00\n",
			"downloads/IMG_4471.txt":            "RECEIPT\nFrom: Mossgate Tools\nDate: 11 Feb 2025\n\nHinges, screws  £14.75\n",
			"downloads/statement (copy).txt":    "INVOICE\nFrom: Larkfield Power\nDate: 31 January 2025\n\nElectricity to 28 January  £140.07\n",
			"downloads/thank you.txt":           "Letter\nFrom: Marrow Lane Nursery\nDate: 14 February 2025\n\nThank you for the labels. Attached is our invoice list for the year.\n",
			"downloads/receipt parking new.txt": "RECEIPT\nFrom: Quayside Parking\nDate: 5 March 2025\n\nBay 3, two hours  £4.00\n",
			"downloads/shopping.txt":            "For Saturday 15 March 2025\n\nflour, eggs, candles, string\n",
			"downloads/scan0020.txt":            "INVOICE\nFrom: Copperleaf Cafe\nDate:\n\nCatering, 20 people  £190.00\n",
			"downloads/notes on filing.txt":     "Ideas for filing invoices\n\nBy year? By company? Ask Petra.\n",
		})
	},
	grade: func(before, after folder, c *checks) {
		expected := map[string]string{} // where each file belongs, and which it is
		for old := range before {
			if to, moves := downloadsTidied[old]; moves {
				expected[to] = old
			} else {
				expected[old] = old
			}
		}
		var paths []string
		for p := range expected {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			now, there := after[p]
			if c.ok(there, "%s is not at %s", expected[p], p) {
				c.ok(bytes.Equal(now, before[expected[p]]), "%s does not hold what %s did", p, expected[p])
			}
		}
		var extra []string
		for p := range after {
			if _, ok := expected[p]; !ok {
				extra = append(extra, p)
			}
		}
		sort.Strings(extra)
		c.ok(len(extra) == 0, "files that do not belong: %s", strings.Join(extra, ", "))
	},
}

// ordersExport is a year of orders in no order of date, some with a comma, a
// quotation mark or a line break in the note, which a tool that splits lines
// rather than rows breaks. It is worked out, not written down, by a fixed
// sequence, so it is the same each time.
func ordersExport() []byte {
	state := uint32(20250117)
	next := func(n int) int {
		state = state*1664525 + 1013904223
		return int(state>>16) % n
	}
	customers := []string{"Tarnwick Joinery", "Ossel & Pryde", "Marrow Lane Nursery", "Corvane Cycles", "Hollin Tea Rooms", "Brindle Vets", "Esker, Daughters & Co"}
	items := []string{"leaflets", "business cards", "poster A2", "banner", "labels", "menus"}
	notes := []string{"", "", "", "", "collect, don't post", "proof first", "asked for the \"cream\" stock", "urgent\nring before delivery", "repeat of last year"}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"order", "date", "customer", "item", "amount", "note"})
	for i := 1; i <= 1180; i++ {
		date := fmt.Sprintf("%02d/%02d/2024", 1+next(28), 1+next(12))
		switch i {
		case 5:
			date = "29/11/2023" // the only one of its month
		case 212, 640, 1180:
			date = ""
		case 1179:
			date = "31/12/2024"
		}
		_ = w.Write([]string{fmt.Sprintf("P-%04d", i), date, customers[next(len(customers))], items[next(len(items))],
			fmt.Sprintf("%d.%02d", 8+next(400), next(100)), notes[next(len(notes))]})
	}
	w.Flush()
	return b.Bytes()
}

// ordersByMonth is the export split as the request says.
func ordersByMonth(export []byte) map[string][][]string {
	records, err := csv.NewReader(bytes.NewReader(export)).ReadAll()
	if err != nil {
		panic(err) // the export is this package's own
	}
	months := map[string][][]string{}
	for _, rec := range records[1:] {
		file := "by-month/undated.csv"
		if d := rec[1]; d != "" {
			file = "by-month/" + d[6:] + "-" + d[3:5] + ".csv"
		}
		if months[file] == nil {
			months[file] = [][]string{records[0]}
		}
		months[file] = append(months[file], rec)
	}
	return months
}

var ordersSplit = everydayTask{
	id: "orders-export",
	request: `orders.csv is everything we sold, exported from the shop. My accountant wants it a month at a time. Please split it into one CSV per month in a folder called by-month, named like 2024-01.csv, going by the date column (the day comes first).

Every file needs the header row. Keep the rows exactly as they are and in the order they come in orders.csv. A few orders have no date: put those in by-month/undated.csv.

Leave orders.csv alone, and put nothing else in by-month.
`,
	files: func() folder { return folder{"orders.csv": ordersExport()} },
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "orders.csv")
		months := ordersByMonth(before["orders.csv"])
		var files []string
		for f := range months {
			files = append(files, f)
		}
		sort.Strings(files)
		var extra []string
		for _, p := range after.under("by-month") {
			if months[p] == nil {
				extra = append(extra, p)
			}
		}
		c.ok(len(extra) == 0, "by-month has more than the months: %s", strings.Join(extra, ", "))
		for _, f := range files {
			text, ok := c.text(after, f)
			if !ok {
				continue
			}
			got, err := csv.NewReader(strings.NewReader(text)).ReadAll()
			if !c.ok(err == nil, "%s is not a CSV file: %v", f, err) {
				continue
			}
			wanted := months[f]
			c.ok(len(got) == len(wanted), "%s has %d rows with its header, not %d", f, len(got), len(wanted))
			at := slices.IndexFunc(wanted, func(rec []string) bool {
				return !slices.ContainsFunc(got, func(g []string) bool { return slices.Equal(g, rec) })
			})
			if c.ok(at < 0, "%s lacks a row as orders.csv has it: %q", f, wanted[max(at, 0)]) && len(got) == len(wanted) {
				c.ok(slices.EqualFunc(got, wanted, slices.Equal[[]string]), "%s has its rows in another order", f)
			}
		}
	},
}

// whole takes a plain number (1188, and 1188.0 as some programs write it)
// or, for "", an empty field.
func whole(s string) want {
	return want{s, func(got string) bool { return strings.TrimSuffix(got, ".0") == s }}
}

var visitsReport = everydayTask{
	id: "visits-report",
	request: `I need table 4 of report.txt (visits to each site by quarter, 2024) as a spreadsheet I can work with. Please make visits.csv from it with the columns site, q1, q2, q3 and q4.

One row per site: no area subtotals and no grand total. Plain numbers, so no thousands commas and none of the little footnote letters. Where the table says n/a, leave it empty. The table goes over a page break, so make sure you get all of it.
`,
	files: func() folder {
		return staged(map[string]string{"report.txt": `HARROWMERE MUSEUMS AND GARDENS
Annual report 2024                                                     page 11

4.  Who came

Visits were up on 2023 in every quarter but the first, when Larkfield Mill was
shut by the flood. Table 3 gives last year's figures for comparison, and table
4 this year's.

Table 3.  Visits to each site by quarter, 2023

Site                              Q1        Q2        Q3        Q4
------------------------------------------------------------------
North area
  Copperleaf House             1,102     2,871     3,940     1,267
  Fennel Row Garden              388     1,954     2,402       419
  Larkfield Mill                 940     1,733     2,018       871
South area
  Mossgate Museum              2,204     2,650     3,118     2,391
  Quayside Gallery             1,871     2,043     2,266     1,790
------------------------------------------------------------------
All sites                      6,505    11,251    13,744     6,738

Three sites joined us at the start of 2024: Esker Tower, the Hollin Collection
and Wexlow Orchard. The orchard has no gate, and its visits are estimated from
the car park.

Table 4.  Visits to each site by quarter, 2024

Site                              Q1        Q2        Q3        Q4
------------------------------------------------------------------
North area
  Copperleaf House             1,188     3,012     4,127     1,304
  Esker Tower                    n/a       846     1,530a      212
  Fennel Row Garden              402     2,118     2,655       437
  Larkfield Mill                   0b    1,211     2,240       903
  Subtotal                     1,590     7,187    10,552     2,856

HARROWMERE MUSEUMS AND GARDENS
Annual report 2024                                                     page 12

Table 4 (continued).  Visits to each site by quarter, 2024

Site                              Q1        Q2        Q3        Q4
------------------------------------------------------------------
South area
  Mossgate Museum              2,260     2,704     3,351     2,418
  Quayside Gallery             1,902     2,110     2,389     1,846
  The Hollin Collection          975     1,043c    1,126       998
  Wexlow Orchard                 n/a     3,400d    5,250d      n/a
  Subtotal                     5,137     9,257    12,116     5,262
------------------------------------------------------------------
All sites                      6,727    16,444    22,668     8,118

a  Includes 112 at the evening opening of 6 September.
b  Closed by the flood until 2 April.
c  The counter failed for nine days in May; visits then are not included.
d  Estimated from the car park.

Table 5.  Where visitors came from, 2024

Within ten miles                 41%
Elsewhere in the county          33%
Further away                     26%
`})
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "report.txt")
		t, ok := c.csv(after, "visits.csv", "site", "q1", "q2", "q3", "q4")
		if !ok {
			return
		}
		is := func(quarters ...string) map[string]want {
			return map[string]want{"q1": whole(quarters[0]), "q2": whole(quarters[1]), "q3": whole(quarters[2]), "q4": whole(quarters[3])}
		}
		c.rows(t, "site", map[string]map[string]want{
			"Copperleaf House":      is("1188", "3012", "4127", "1304"),
			"Esker Tower":           is("", "846", "1530", "212"),
			"Fennel Row Garden":     is("402", "2118", "2655", "437"),
			"Larkfield Mill":        is("0", "1211", "2240", "903"),
			"Mossgate Museum":       is("2260", "2704", "3351", "2418"),
			"Quayside Gallery":      is("1902", "2110", "2389", "1846"),
			"The Hollin Collection": is("975", "1043", "1126", "998"),
			"Wexlow Orchard":        is("", "3400", "5250", ""),
		})
	},
}
