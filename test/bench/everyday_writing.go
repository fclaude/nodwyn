package main

import (
	"regexp"
	"slices"
	"sort"
	"strings"
)

// The everyday tasks about prose: minutes, letters, a policy and a report.
// What is graded is what the text must say and the shape it was asked for,
// never how well it reads: that takes a person.

var isoDate = regexp.MustCompile(`\b20\d\d-\d\d-\d\d\b`)

// unnumbered is where numbered puts a list item without a number.
const unnumbered = "a bullet with no number"

// numbered are the items of a section by the number they begin with, such as
// A6 or 2.3, bold or not: an item's text goes on over the lines and the
// deeper items under it.
func numbered(lines []string, form *regexp.Regexp) map[string]string {
	items := map[string]string{}
	at := ""
	for _, line := range lines {
		text, item := bullet(line)
		if !item {
			text = line
		}
		deeper := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		if item {
			start := strings.TrimLeft(text, "*_([`§ ")
			if rest, ok := strings.CutPrefix(strings.ToLower(start), "section "); ok {
				start = rest
			}
			if m := form.FindStringIndex(start); m != nil && m[0] == 0 {
				at = start[:m[1]]
			} else if !deeper || at == "" {
				at = unnumbered
			}
		}
		if at != "" && headingLevel(line) == 0 && (item || strings.TrimSpace(line) != "") {
			items[at] = strings.TrimSpace(items[at] + " " + strings.TrimSpace(text))
		}
	}
	return items
}

func keys(m map[string]string) []string {
	out := []string{}
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var meetingNotes = everydayTask{
	id: "meeting-notes",
	request: `The notes folder has my notes from the last three committee meetings. Please merge them into one minutes.md I can send round, with two sections, "Decisions" and "Actions".

Decisions: a bullet for each decision that still stands, starting with its number (D1 and so on). Leave out any that a later meeting overturned.

Actions: a heading for each person who has something left to do, with a bullet for each of their open actions that starts with its number and ends with the date it is due, as YYYY-MM-DD. Things that got done are left out. Where a later meeting changed who does it or when, go by the later one.

Leave my notes as they are.
`,
	files: func() folder {
		return staged(map[string]string{
			"notes/2025-02-04.md": `# Committee, 4 February 2025

Here: Imre, Sunniva, Teodor, Wren

- D1 we open the reading room on Saturdays from April
- D2 lending limit goes up from four books to six
- A1 Imre to get two quotes for the shelving, by 18 Feb
- A2 Sunniva to ask the council about heating on Saturdays, by 18 Feb
- A3 Teodor to draft the volunteers' rota, by 25 Feb
- A4 Wren to order date stamps, by 11 Feb
`,
			"notes/2025-02-18.md": `# Committee, 18 February 2025

Here: Imre, Sunniva, Wren (Teodor away until March)

Went through the list. A1 done, two quotes in. A4 done, stamps are in the drawer.
Sunniva has had no answer from the council yet, so A2 stays with her, now 4 March.
Teodor can't do the rota while he's away: A3 goes to Sunniva, by 7 March.

- D3 we take the cheaper shelving quote
- A5 Wren to make a poster for the Saturday opening, by 1 March
- A6 Imre to order the shelves, by 28 Feb
`,
			"notes/2025-03-04.md": `# Committee, 4 March 2025

Here: everyone

Heating is on for Saturdays, the council wrote back, so A2 is done.
Sunniva has half the rota and wants until 11 March for A3. Fine.
Six books each has emptied the shelves. D4 the lending limit goes back to four.
A5: the printer broke. Wren will have the poster by 14 March instead.
A6: shelves ordered but not delivered. Imre keeps it open and chases them, 21 March.

- A7 Teodor to book a speaker for the opening, by 28 March
- A8 Imre to print new spine labels, by 28 March
- A9 Teodor to put the new hours on the website, by 25 March
`,
		})
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, before.under("notes")...)
		text, ok := c.text(after, "minutes.md")
		if !ok {
			return
		}
		decisions, ok := section(text, "decisions")
		if c.ok(ok, "minutes.md has no Decisions section") {
			got := keys(numbered(decisions, regexp.MustCompile(`\bD\d+\b`)))
			c.ok(slices.Equal(got, []string{"D1", "D3", "D4"}), "the decisions are %v, not D1, D3 and D4", got)
		}
		lines, ok := section(text, "actions")
		if !c.ok(ok, "minutes.md has no Actions section") {
			return
		}
		// A person's name on a line of its own, a heading or not, is whose
		// the bullets after it are.
		of := map[string][]string{}
		who := ""
		for _, line := range lines {
			if _, item := bullet(line); !item && strings.TrimSpace(line) != "" {
				for _, name := range []string{"Imre", "Sunniva", "Teodor", "Wren"} {
					if strings.HasPrefix(strings.Trim(strings.TrimSpace(line), "#*_ "), name) {
						who = name
					}
				}
			}
			of[who] = append(of[who], line)
		}
		owns := map[string]map[string]string{
			"Imre":    {"A6": "2025-03-21", "A8": "2025-03-28"},
			"Sunniva": {"A3": "2025-03-11"},
			"Teodor":  {"A7": "2025-03-28", "A9": "2025-03-25"},
			"Wren":    {"A5": "2025-03-14"},
		}
		for _, name := range []string{"Imre", "Sunniva", "Teodor", "Wren"} {
			got := numbered(of[name], regexp.MustCompile(`\bA\d+\b`))
			c.ok(slices.Equal(keys(got), keys(owns[name])), "%s has the actions %v, not %v", name, keys(got), keys(owns[name]))
			for _, a := range keys(owns[name]) {
				dates := isoDate.FindAllString(got[a], -1)
				c.ok(len(dates) > 0 && dates[len(dates)-1] == owns[name][a], "%s is due %v, not %s", a, dates, owns[name][a])
			}
		}
		c.ok(len(numbered(of[""], regexp.MustCompile(`\bA\d+\b`))) == 0, "there are actions under nobody's name")
	},
}

const renewalLetter = `Harrowmere Allotments
The Pavilion, Fennel Row

Dear [NAME],

Plot [PLOT] is yours for another year if you would like it. The rent is
[RENT], due by [DUE].

You can pay at the pavilion on Saturday mornings or by bank transfer. Please
put "[PLOT]" as the reference, so we know the [RENT] is from you.

With best wishes,
Petra Lindqvane
Secretary
`

// renewals are the holders who have not paid, as their letters say it.
var renewals = [][4]string{ // name, plot, rent, due
	{"Imre Falk", "A02", "£45.00", "1 April 2025"},
	{"Bettany Oduya", "A07", "£67.50", "1 April 2025"},
	{"Calder Voss", "B01", "£45.00", "15 April 2025"},
	{"Marguerite Esker", "B04", "£22.50", "1 April 2025"},
	{"Joss Tarrant", "C03", "£90.00", "30 April 2025"},
	{"Edda Winslow", "C10", "£45.00", "1 April 2025"},
}

func renewal(r [4]string) string {
	return strings.NewReplacer("[NAME]", r[0], "[PLOT]", r[1], "[RENT]", r[2], "[DUE]", r[3]).Replace(renewalLetter)
}

var renewalLetters = everydayTask{
	id: "renewal-letters",
	request: `Please write the allotment renewal letters. letter.txt is the wording and holders.csv is the list. Everyone who hasn't paid yet gets a letter, in letters/ and named by plot, like letters/A01.txt. Those who have paid don't get one.

Fill in the four things in square brackets and change nothing else in the wording. The name goes first name first. Rent is written like £12.50 and the due date like 3 May 2025.
`,
	files: func() folder {
		return staged(map[string]string{
			"letter.txt": renewalLetter,
			"holders.csv": `plot,holder,rent,due,paid
A02,"Falk, Imre",45,2025-04-01,no
A05,"Marr, Sunniva",45,2025-04-01,yes
A07,"Oduya, Bettany",67.5,2025-04-01,
B01,"Voss, Calder",45,2025-04-15,no
B02,"Quill, Teodor",45,2025-04-01,yes
B04,"Esker, Marguerite",22.5,2025-04-01,no
C03,"Tarrant, Joss",90,2025-04-30,no
C08,"Haddle, Wren",67.5,2025-04-01,yes
C10,"Winslow, Edda",45,2025-04-01,no
`,
		})
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "letter.txt", "holders.csv")
		lines := func(s string) string {
			var out []string
			for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
				out = append(out, strings.TrimRight(l, " \t"))
			}
			return strings.Join(out, "\n")
		}
		var asked []string
		for _, r := range renewals {
			p := "letters/" + r[1] + ".txt"
			asked = append(asked, p)
			if text, ok := c.text(after, p); ok {
				c.ok(lines(text) == lines(renewal(r)), "%s is not the letter for %s, %s, %s", p, r[0], r[2], r[3])
			}
		}
		for _, p := range after.under("letters") {
			c.ok(slices.Contains(asked, p), "%s is a letter nobody should get", p)
		}
	},
}

var leavePolicy = everydayTask{
	id: "leave-policy",
	request: `We rewrote our leave policy this year and I need to tell staff what is really different. Compare policy-2023.md and policy-2025.md and write differences.md with three sections:

- "Changed": rules that are in both but now say something different (a number, a date, who approves). One bullet each: the section number in the 2025 policy, what the rule was, then what it is now, in that order.
- "New": rules only the 2025 policy has, one bullet each, starting with the section number.
- "Dropped": rules only the 2023 policy has, one bullet each, starting with the 2023 section number.

A lot was only reworded or moved, and those shouldn't be in the list at all. Leave both policies alone.
`,
	files: func() folder {
		return staged(map[string]string{
			"policy-2023.md": `# Leave policy (2023)

## 1. Annual leave
1.1 Full-time staff have 25 days of paid leave a year, besides public holidays.
1.2 The leave year runs from 1 April to 31 March.
1.3 Up to 5 unused days may be carried into the next leave year.
1.4 Staff may buy up to 3 extra days of leave a year.

## 2. Asking for leave
2.1 Leave is requested at least 14 days before it starts.
2.2 More than ten working days in a row needs the approval of the head of department.

## 3. Sickness
3.1 Staff who are ill tell their manager before 9.30 on the first day.
3.2 A doctor's note is needed from the eighth day of an absence.

## 4. Parents
4.1 A birth parent has 26 weeks of leave on full pay.
4.2 The other parent has 2 weeks of leave on full pay.

## 5. Other leave
5.1 Up to five days of paid leave are given on the death of a close relative.
5.2 Unpaid leave of up to four weeks may be approved by the line manager.
`,
			"policy-2025.md": `# Leave policy (2025)

## 1. When you are ill
1.1 Let your manager know by half past nine in the morning on your first day off.
1.2 If you are away for more than seven days, we need a note from a doctor.

## 2. Holiday
2.1 If you work full time you get twenty-five days' paid holiday a year, and public holidays on top.
2.2 The holiday year is the calendar year, 1 January to 31 December.
2.3 You can carry up to 3 days you have not used into the next holiday year.

## 3. Booking holiday
3.1 Ask at least 21 days before your holiday starts.
3.2 Your head of department has to agree to anything longer than ten working days together.

## 4. Becoming a parent
4.1 If you give birth, you get twenty-six weeks' leave on full pay.
4.2 If you are the other parent, you get 4 weeks' leave on full pay.

## 5. Other time off
5.1 If a close relative dies, you can take up to five days, paid.
5.2 You can take up to four weeks without pay if your head of department agrees.
5.3 You can take 2 paid days a year to volunteer for a charity.
`,
		})
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "policy-2023.md", "policy-2025.md")
		text, ok := c.text(after, "differences.md")
		if !ok {
			return
		}
		rule := regexp.MustCompile(`\b\d\.\d\b`)
		for _, s := range []struct {
			name  string
			rules []string
		}{{"changed", []string{"2.2", "2.3", "3.1", "4.2", "5.2"}}, {"new", []string{"5.3"}}, {"dropped", []string{"1.4"}}} {
			lines, ok := section(text, s.name)
			if !c.ok(ok, "differences.md has no %s section", s.name) {
				continue
			}
			got := numbered(lines, rule)
			c.ok(slices.Equal(keys(got), s.rules), "%s lists the rules %v, not %v", s.name, keys(got), s.rules)
			if s.name != "changed" {
				continue
			}
			for _, r := range []struct{ rule, was, is string }{
				{"2.2", `april`, `january|calendar year`},
				{"2.3", `\b(5|five)\b`, `\b(3|three)\b`},
				{"3.1", `\b(14|fourteen|two weeks)\b`, `\b(21|twenty-one|three weeks)\b`},
				{"4.2", `\b(2|two)\b`, `\b(4|four)\b`},
				{"5.2", `line manager`, `head of department|department head`},
			} {
				// What the bullet says after its own number: the old
				// value comes first and the new one after it.
				_, says, _ := strings.Cut(strings.ToLower(got[r.rule]), r.rule)
				says = rule.ReplaceAllString(says, "")
				was := regexp.MustCompile(r.was).FindStringIndex(says)
				right := was != nil && regexp.MustCompile(r.is).MatchString(says[was[1]:])
				c.ok(right, "the bullet for %s does not say what it was and then what it is: %q", r.rule, got[r.rule])
			}
		}
	},
}

var footbridgeReport = everydayTask{
	id: "footbridge-report",
	request: `Please summarise report.txt for the parish newsletter, in summary.md. The shape has to be:

- a title on the first line
- exactly four bullet points, none longer than 20 words
- one closing sentence, saying what the council will decide and on what date

110 words at most in all, title included.

It must say what the work will cost, the dates the bridge will be shut from and to, how many people answered the survey and what percentage were in favour. Some of the figures and dates in the report were corrected further on, so use the final ones, and don't mention the ones they replaced.
`,
	files: func() folder {
		return staged(map[string]string{"report.txt": `REPAIRING THE MILL LANE FOOTBRIDGE
Report to Harrowmere Parish Council, September 2025

1. Why the bridge needs work

The footbridge at Mill Lane was built in 1931 to take mill workers over the
Larkbeck. It carries about 900 people on a weekday, most of them walking to the
school or the station. The inspection of May 2025 found that the deck boards are
sound but that both main beams have lost up to a fifth of their thickness to
rust, and that the handrail on the downstream side is loose in eleven places.
The engineers do not think the bridge is dangerous today. They do think it will
have to be closed within two years if nothing is done.

2. What could be done

Three courses were looked at. The first is to close the bridge and send people
round by the road, which adds twelve minutes to the walk to school. The second is
to replace the bridge, which the engineers put at a little over 1.2 million
pounds and which could not begin before 2028. The third is to plate the beams,
replace the handrail on both sides and repaint. This report recommends the third.

3. What it costs

The engineers' first estimate for the repair, in June, was 412,000 pounds. That
did not include the scaffold over the water, which the river authority now
requires. See section 6 for the corrected figure.

4. When it would happen

The work takes seven weeks and has to be done with the bridge shut. The first
plan was to shut it from 6 October to 21 November, which would have taken in the
half-term holiday. The scaffold cannot be had before November, so that plan has
been given up. The bridge would now be shut from 3 November to 19 December 2025.
A minibus would run between the two sides of the river at school times.

5. What people think

A survey was put through doors in July and was open online until 31 August. At the
time the first draft of this report was written, 587 people had answered and 68 per
cent of them were in favour of the repair. With the late paper forms counted, the
final result is 641 answers, with 73 per cent in favour, 15 per cent against and
the rest undecided. The commonest worry was the walk to school in the dark while the
bridge is shut.

6. Corrections since the first draft

The cost of the repair, with the scaffold, is 438,500 pounds. The county will pay
half of it. The survey figures in section 5 are final.

7. What happens next

The council is asked to decide whether to go ahead with the repair at its meeting on
14 October 2025. If it agrees, the contract will be signed the same week.
`})
	},
	grade: func(before, after folder, c *checks) {
		c.untouched(before, after, "report.txt")
		text, ok := c.text(after, "summary.md")
		if !ok {
			return
		}
		text = strings.TrimSpace(text)
		count := 0
		for _, line := range strings.Split(text, "\n") {
			if b, item := bullet(line); item {
				line = b // a list's own number is no word
			}
			count += words(line)
		}
		c.ok(count <= 110, "the summary has %d words, more than 110", count)
		title, rest, _ := strings.Cut(text, "\n")
		_, item := bullet(title)
		c.ok(!item && words(title) > 0, "the first line is no title: %q", title)
		var bullets []string
		var closing []string
		inBullet := false
		for _, line := range strings.Split(rest, "\n") {
			b, item := bullet(line)
			switch {
			case item:
				bullets, inBullet = append(bullets, b), true
			case strings.TrimSpace(line) == "":
				inBullet = false
			case inBullet && strings.HasPrefix(line, " "):
				bullets[len(bullets)-1] += " " + strings.TrimSpace(line)
			default:
				closing, inBullet = append(closing, strings.TrimSpace(line)), false
			}
		}
		c.ok(len(bullets) == 4, "there are %d bullet points, not four", len(bullets))
		for _, b := range bullets {
			c.ok(words(b) <= 20, "a bullet point has %d words: %q", words(b), b)
		}
		end := strings.Join(closing, " ")
		stops := regexp.MustCompile(`[.!?](\s|$)`).FindAllString(strings.Trim(end, "*_ ")+" ", -1)
		c.ok(len(closing) > 0 && len(stops) <= 1, "the close is not one sentence: %q", end)
		day := func(d, month string) *regexp.Regexp {
			short := month[:3]
			return regexp.MustCompile(`(?i)\b(` + d + `(st|nd|rd|th)?( of)? ` + short + `[a-z]*|` + short + `[a-z]* ` + d + `(st|nd|rd|th)?)\b`)
		}
		c.ok(day("14", "October").MatchString(end), "the close does not give the date of the decision, 14 October: %q", end)
		all := strings.ReplaceAll(text, ",", "")
		for _, f := range []struct{ what, form string }{
			{"the cost, 438,500", `\b438500\b|\b438\.5k\b`}, {"the 641 answers", `\b641\b`}, {"the 73 per cent in favour", `\b73\s?(%|per ?cent)`},
		} {
			c.ok(regexp.MustCompile(f.form).MatchString(all), "the summary does not give %s", f.what)
		}
		c.ok(day("3", "November").MatchString(all), "the summary does not say the bridge shuts on 3 November")
		c.ok(day("19", "December").MatchString(all), "the summary does not say the bridge is shut to 19 December")
		stale := regexp.MustCompile(`\b(412000|587|68\s?(%|per ?cent)|6 October|21 November)`).FindString(all)
		c.ok(stale == "", "the summary gives a figure the report corrected: %s", stale)
	},
}
