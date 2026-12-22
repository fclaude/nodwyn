package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// everydayTask is work a person might hand over that is not code: a plain
// folder of documents, a request in their words, and a grader that reads the
// folder afterwards. The grader checks what the request states (figures,
// rows, names, files that must stay as they were) and accepts any reasonable
// form of the rest; everything it requires, the request says.
type everydayTask struct {
	// id is in the path the model works in, so it names the subject and
	// never what makes the task hard.
	id      string
	request string
	files   func() folder
	grade   func(before, after folder, c *checks)
}

func everydayByID(id string) (everydayTask, bool) {
	for _, t := range everydayTasks {
		if t.id == id {
			return t, true
		}
	}
	return everydayTask{}, false
}

func isEveryday(id string) bool {
	_, ok := everydayByID(id)
	return ok
}

// folder is a folder's files: slash-separated paths and contents.
type folder map[string][]byte

// under are the paths in dir, sorted.
func (f folder) under(dir string) []string {
	var paths []string
	for p := range f {
		if strings.HasPrefix(p, dir+"/") {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	return paths
}

func (f folder) write(dir string) error {
	for p, content := range f {
		file := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// What is read back of a folder is bounded: the model wrote it, and a run
// that went wrong may have left anything there.
const (
	maxFolderFiles = 5000
	maxFileRead    = 16 << 20
	maxFolderRead  = 128 << 20
	maxListed      = 500
)

// readFolder reads the files under dir. nodwyn's own directory is left out,
// as it is from a commit task's patch: a variant's Scheme is there. What is
// not an ordinary file, or is past the bounds, has a line saying so for its
// content, which no grader takes for a right one; sizes has what each
// file really takes, and whole is false when there are too many to read.
func readFolder(dir string) (after folder, sizes map[string]int64, whole bool, err error) {
	after, sizes, whole = folder{}, map[string]int64{}, true
	total := int64(0)
	err = filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		p := filepath.ToSlash(rel)
		if d.IsDir() {
			if p == ".nodwyn" {
				return filepath.SkipDir
			}
			return nil
		}
		if len(after) == maxFolderFiles {
			whole = false
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sizes[p] = info.Size()
		switch {
		case !info.Mode().IsRegular():
			after[p] = []byte("(not an ordinary file: " + info.Mode().Type().String() + ")")
			return nil
		case info.Size() > maxFileRead || total+info.Size() > maxFolderRead:
			after[p] = []byte("(too large to read)")
			return nil
		}
		total += info.Size()
		after[p], err = os.ReadFile(file)
		return err
	})
	return after, sizes, whole, err
}

// change is one file the run added, removed or changed.
type change struct {
	Path   string `json:"path"`
	Change string `json:"change"` // "added", "modified" or "removed"
	// Bytes and SHA256 are the file's as the run left it; a removed file has
	// neither, and one that was not read has no hash.
	Bytes  int64  `json:"bytes,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

// changeList is what an everyday attempt keeps where a commit task keeps its
// patch: which files changed, not what is in them, at most maxListed of them.
type changeList struct {
	Changed int      `json:"changed"`
	Files   []change `json:"files"`
	// Omitted is how many more changed than are listed.
	Omitted int `json:"omitted,omitempty"`
}

func listChanges(before, after folder, sizes map[string]int64) changeList {
	var l changeList
	add := func(p, how string) {
		l.Changed++
		if len(l.Files) == maxListed {
			l.Omitted++
			return
		}
		c := change{Path: p, Change: how}
		if how != "removed" {
			c.Bytes = sizes[p]
			if int64(len(after[p])) == c.Bytes {
				sum := sha256.Sum256(after[p])
				c.SHA256 = hex.EncodeToString(sum[:])
			}
		}
		l.Files = append(l.Files, c)
	}
	paths := map[string]bool{}
	for p := range before {
		paths[p] = true
	}
	for p := range after {
		paths[p] = true
	}
	var order []string
	for p := range paths {
		order = append(order, p)
	}
	sort.Strings(order)
	for _, p := range order {
		old, was := before[p]
		now, is := after[p]
		switch {
		case !was:
			add(p, "added")
		case !is:
			add(p, "removed")
		case !bytes.Equal(old, now):
			add(p, "modified")
		}
	}
	return l
}

// attemptEveryday stages an everyday task (its files in a new folder that is
// no git repository), runs nodwyn in it on the request alone, keeps the list
// of what changed and grades the folder. The folder itself is then removed,
// as a commit task's checkout is.
func attemptEveryday(ctx context.Context, o options, bin string, t task, dir string, r *result) {
	et, ok := everydayByID(t.id)
	if !ok {
		r.Error = "no everyday task is named " + t.id
		return
	}
	if err := freshDir(dir); err != nil {
		r.Error = err.Error()
		return
	}
	work := filepath.Join(dir, "folder")
	defer os.RemoveAll(work)
	before := et.files()
	if err := before.write(work); err != nil {
		r.Error = err.Error()
		return
	}
	if err := os.WriteFile(filepath.Join(dir, "task.md"), []byte(et.request), 0o644); err != nil {
		r.Error = err.Error()
		return
	}
	start := time.Now()
	runErr := runOnHost(ctx, o, bin, work, dir, true)
	r.runInfo = collect(dir)
	r.Seconds = time.Since(start).Round(time.Second).Seconds()
	if runErr != nil {
		r.Error = runErr.Error()
	}
	if ctx.Err() != nil {
		return
	}
	after, sizes, whole, err := readFolder(work)
	if err != nil {
		r.grade = grade{How: "error: " + err.Error()}
		return
	}
	list := listChanges(before, after, sizes)
	r.FilesChanged = list.Changed
	data, err := json.MarshalIndent(list, "", "  ")
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "changes.json"), append(data, '\n'), 0o644)
	}
	if err != nil {
		r.grade = grade{How: "error: " + err.Error()}
		return
	}
	r.grade = gradeEveryday(et, before, after, whole)
}

// gradeEveryday grades what the run left. A task is resolved when every
// check passes; how many did is kept beside it, as a commit task's
// fail-to-pass count is, to tell a near miss from no work at all.
func gradeEveryday(t everydayTask, before, after folder, whole bool) grade {
	if whole && listChanges(before, after, nil).Changed == 0 {
		return graded(false, "nothing changed")
	}
	c := &checks{}
	c.ok(whole, "the folder holds more than %d files", maxFolderFiles)
	t.grade(before, after, c)
	g := graded(len(c.failed) == 0, "checks")
	g.Checks = fmt.Sprintf("%d/%d", c.made-len(c.failed), c.made)
	g.ChecksFailed = c.failed
	return g
}

// checks collects a grader's checks: how many it made, and for each that
// failed, what is wrong with the folder.
type checks struct {
	made   int
	failed []string
}

func (c *checks) ok(right bool, wrong string, args ...any) bool {
	c.made++
	if !right {
		c.failed = append(c.failed, tail(fmt.Sprintf(wrong, args...), 300))
	}
	return right
}

// untouched checks that each file is as it was staged, byte for byte.
func (c *checks) untouched(before, after folder, paths ...string) {
	for _, p := range paths {
		now, there := after[p]
		c.ok(there && bytes.Equal(now, before[p]), "%s was changed, moved or removed", p)
	}
}

// nothingElse checks that every new file is one the request asked for: only
// where the request says to leave nothing else behind.
func (c *checks) nothingElse(before, after folder, asked ...string) {
	var extra []string
	for p := range after {
		if _, was := before[p]; !was && !slices.Contains(asked, p) {
			extra = append(extra, p)
		}
	}
	sort.Strings(extra)
	c.ok(len(extra) == 0, "files nobody asked for: %s", strings.Join(extra, ", "))
}

// text is a file the request asked for, or false.
func (c *checks) text(after folder, p string) (string, bool) {
	data, there := after[p]
	if !c.ok(there, "there is no %s", p) {
		return "", false
	}
	return strings.ReplaceAll(strings.TrimPrefix(string(data), "\ufeff"), "\r\n", "\n"), true
}

// table is a CSV file: its columns by normalised name, and its rows.
type table struct {
	name string
	rows []map[string]string
}

// column is a column's name as graders compare it: "Bank amount",
// "bank_amount" and "BankAmount" are one.
func column(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// csv reads a CSV the request asked for, with the columns it named in any
// order: separated by commas, semicolons or tabs, quoted or not, with a byte
// order mark and either line ending. Other columns are let be.
func (c *checks) csv(after folder, p string, columns ...string) (table, bool) {
	t := table{name: p}
	text, there := c.text(after, p)
	if !there {
		return t, false
	}
	records, err := readCSV(text)
	if !c.ok(err == nil && len(records) > 0, "%s is not a CSV file with a header: %v", p, err) {
		return t, false
	}
	var header []string
	for _, h := range records[0] {
		header = append(header, column(h))
	}
	for _, want := range columns {
		if !c.ok(slices.Contains(header, column(want)), "%s has no column %s", p, want) {
			return t, false
		}
	}
	for _, rec := range records[1:] {
		row := map[string]string{}
		for i, h := range header {
			if i < len(rec) {
				row[h] = strings.TrimSpace(rec[i])
			}
		}
		t.rows = append(t.rows, row)
	}
	return t, true
}

// readCSV parses text, its separator the one its first line has most of, and
// leaves out rows with nothing in them.
func readCSV(text string) ([][]string, error) {
	first, _, _ := strings.Cut(text, "\n")
	comma := ','
	for _, sep := range ";\t" {
		if strings.Count(first, string(sep)) > strings.Count(first, string(comma)) {
			comma = sep
		}
	}
	r := csv.NewReader(strings.NewReader(text))
	r.Comma, r.FieldsPerRecord = comma, -1
	var out [][]string
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(strings.Join(rec, "")) != "" {
			out = append(out, rec)
		}
	}
}

// want is what one field must hold: a name for the report, and the test.
type want struct {
	says string
	is   func(got string) bool
}

// same takes text that differs in capitals, spaces or the shape of its
// quotes and dashes.
func same(s string) want {
	return want{s, func(got string) bool { return plain(got) == plain(s) }}
}

// exactly takes the text as given and no other.
func exactly(s string) want { return want{s, func(got string) bool { return got == s }} }

// figure takes a number however it is written (1250, 1,250.00, £1,250), to a
// tenth of a penny: a sum made in floating point is not a wrong sum.
func figure(f float64) want {
	return want{strconv.FormatFloat(f, 'f', -1, 64), func(got string) bool {
		n, ok := amount(got)
		return ok && math.Abs(n-f) < 0.001
	}}
}

func plain(s string) string {
	s = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "–", "-", "—", "-", "\u00a0", " ").Replace(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

var amountForm = regexp.MustCompile(`^[-+]?(\d{1,3}(,\d{3})+|\d+)(\.\d+)?$`)

// amount reads a number written alone: with a currency sign, thousands
// commas, a minus before or after the sign, or in an accountant's brackets.
func amount(s string) (float64, bool) {
	s = strings.NewReplacer("£", "", "€", "", "$", "", "−", "-", "\u00a0", "", " ", "").Replace(strings.TrimSpace(s))
	s = strings.TrimSuffix(strings.TrimPrefix(s, "GBP"), "GBP")
	negative := strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")
	if negative {
		s = s[1 : len(s)-1]
	}
	if !amountForm.MatchString(s) {
		return 0, false
	}
	f, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", ""), 64)
	if negative {
		f = -f
	}
	return f, err == nil
}

// rows checks that t has exactly the rows wanted, by their key column, and
// each field a row's wants name. The order of rows is not looked at.
func (c *checks) rows(t table, key string, wanted map[string]map[string]want) {
	seen := map[string]int{}
	names := map[string]string{}
	for k := range wanted {
		names[plain(k)] = k
	}
	for _, row := range t.rows {
		got := row[column(key)]
		k, known := names[plain(got)]
		if !c.ok(known, "%s has a row for %q, which does not belong there", t.name, got) {
			continue
		}
		if seen[k]++; seen[k] > 1 {
			c.ok(false, "%s has %s more than once", t.name, k)
			continue
		}
		var fields []string
		for f := range wanted[k] {
			fields = append(fields, f)
		}
		sort.Strings(fields)
		for _, f := range fields {
			w := wanted[k][f]
			c.ok(w.is(row[column(f)]), "%s: %s of %s is %q, not %q", t.name, f, k, row[column(f)], w.says)
		}
	}
	var missing []string
	for k := range wanted {
		if seen[k] == 0 {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	c.ok(len(missing) == 0, "%s lacks %s", t.name, strings.Join(missing, ", "))
}

// words counts a text's words: what stands between spaces and has a letter
// or a digit in it, so a dash or a list's marker is none.
func words(s string) int {
	n := 0
	for _, w := range strings.Fields(s) {
		if strings.IndexFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			n++
		}
	}
	return n
}

var bulletForm = regexp.MustCompile(`^\s*(?:[-*+•]|\d+[.)])\s+(.*)$`)

// bullet is a list item's text, or false for any other line.
func bullet(line string) (string, bool) {
	m := bulletForm.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// section is the lines of a Markdown text under the heading name, to the
// next heading of the same level or above, or false when there is none. The
// heading that says name and nothing more is taken before one that only has
// it in it, and the deepest of those: a title such as "What has changed" is
// not the section "Changed". A line that is only bold counts as a heading
// below every "#".
func section(text, name string) ([]string, bool) {
	lines := strings.Split(text, "\n")
	from, level, exact := -1, 0, false
	for i, line := range lines {
		l := headingLevel(line)
		says := strings.Trim(plain(line), "#*: ")
		if l == 0 || exact || !strings.Contains(says, plain(name)) {
			continue
		}
		if exact = says == plain(name); exact || l > level {
			from, level = i, l
		}
	}
	if from < 0 {
		return nil, false
	}
	to := from + 1
	for to < len(lines) && (headingLevel(lines[to]) == 0 || headingLevel(lines[to]) > level) {
		to++
	}
	return lines[from+1 : to], true
}

func headingLevel(line string) int {
	line = strings.TrimSpace(line)
	if n := len(line) - len(strings.TrimLeft(line, "#")); n > 0 && n <= 6 && strings.HasPrefix(line[n:], " ") {
		return n
	}
	if len(line) > 4 && strings.HasPrefix(line, "**") && strings.HasSuffix(strings.TrimSuffix(line, ":"), "**") {
		return 7
	}
	return 0
}

// staged is a folder from text files.
func staged(files map[string]string) folder {
	f := folder{}
	for p, s := range files {
		f[path.Clean(p)] = []byte(s)
	}
	return f
}
