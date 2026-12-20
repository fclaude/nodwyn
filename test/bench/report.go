package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"os"
	"sort"
	"strings"
)

// result is one attempt: one line of results.jsonl. It names the task, the
// arm and what was measured, and never the endpoint or its model.
type result struct {
	Label     string `json:"label"`
	Task      string `json:"task"`
	Replicate int    `json:"replicate"`
	grade
	runInfo
	// Nodwyn is the build the attempt ran (git describe of --nodwyn-src),
	// and Scheme the variant's SHA-256, when there is one.
	Nodwyn string `json:"nodwyn"`
	Scheme string `json:"scheme_sha256,omitempty"`
	// Error is why the attempt did not run to a grade, when it did not.
	Error string `json:"error,omitempty"`
}

func readResults(file string) ([]result, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []result
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for n := 1; sc.Scan(); n++ {
		if strings.TrimSpace(sc.Text()) == "" {
			continue
		}
		var r result
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			return nil, fmt.Errorf("%s:%d: %v", file, n, err)
		}
		out = append(out, r)
	}
	return out, sc.Err()
}

func appendResult(file string, r result) error {
	line, err := json.Marshal(r)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(line, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// taskStats is one task's attempts in one arm.
type taskStats struct {
	task                         string
	attempts, graded, resolved   int
	cost                         float64
	costKnown                    int
	requests, toolCalls, seconds float64
	prompt, output               float64
	ends                         map[string]int
}

func (s taskStats) rate() float64 {
	if s.graded == 0 {
		return math.NaN()
	}
	return float64(s.resolved) / float64(s.graded)
}

// byTask groups results by task, in the order tasks first appear.
func byTask(results []result) ([]string, map[string]*taskStats) {
	var order []string
	stats := map[string]*taskStats{}
	for _, r := range results {
		s, ok := stats[r.Task]
		if !ok {
			s = &taskStats{task: r.Task, ends: map[string]int{}}
			stats[r.Task] = s
			order = append(order, r.Task)
		}
		s.attempts++
		if r.Resolved != nil {
			s.graded++
			if *r.Resolved {
				s.resolved++
			}
		}
		if r.Cost != nil {
			s.cost += *r.Cost
			s.costKnown++
		}
		s.requests += float64(r.Requests)
		s.toolCalls += float64(r.ToolCalls)
		s.seconds += r.Seconds
		s.prompt += float64(r.PromptTokens)
		s.output += float64(r.OutputTokens)
		s.ends[r.Status]++
	}
	return order, stats
}

// summary is the report of one arm: totals, then a row per task with its
// resolved count over its attempts and the means per attempt.
func summary(results []result) string {
	var b strings.Builder
	if len(results) == 0 {
		return "No attempts.\n"
	}
	order, stats := byTask(results)
	var t taskStats
	for _, task := range order {
		s := stats[task]
		t.attempts += s.attempts
		t.graded += s.graded
		t.resolved += s.resolved
		t.cost += s.cost
		t.costKnown += s.costKnown
		t.requests += s.requests
		t.toolCalls += s.toolCalls
		t.seconds += s.seconds
		t.prompt += s.prompt
		t.output += s.output
	}
	fmt.Fprintf(&b, "# Benchmark: %s\n\n", results[0].Label)
	fmt.Fprintf(&b, "%d attempts at %d tasks. Resolved %d of %d graded (%s)", t.attempts, len(order), t.resolved, t.graded, percent(t.resolved, t.graded))
	if t.attempts > t.graded {
		fmt.Fprintf(&b, "; %d not graded", t.attempts-t.graded)
	}
	fmt.Fprintf(&b, ".\n\n")
	fmt.Fprintf(&b, "| Total | Cost | Requests | Tool calls | Prompt tokens | Output tokens | Time |\n|---|---|---|---|---|---|---|\n")
	fmt.Fprintf(&b, "| all attempts | %s | %.0f | %.0f | %.0f | %.0f | %s |\n", money(t.cost, t.costKnown, t.attempts), t.requests, t.toolCalls, t.prompt, t.output, duration(t.seconds))
	n := float64(t.attempts)
	fmt.Fprintf(&b, "| per attempt | %s | %.1f | %.1f | %.0f | %.0f | %s |\n\n", money(t.cost/math.Max(1, float64(t.costKnown)), min(t.costKnown, 1), 1), t.requests/n, t.toolCalls/n, t.prompt/n, t.output/n, duration(t.seconds/n))
	fmt.Fprintf(&b, "| Task | Resolved | Cost | Requests | Tool calls | Prompt tokens | Output tokens | Time | Ended |\n|---|---|---|---|---|---|---|---|---|\n")
	for _, task := range order {
		s := stats[task]
		n := float64(s.attempts)
		fmt.Fprintf(&b, "| %s | %d/%d | %s | %.1f | %.1f | %.0f | %.0f | %s | %s |\n", task, s.resolved, s.graded,
			money(s.cost/math.Max(1, float64(s.costKnown)), min(s.costKnown, 1), 1), s.requests/n, s.toolCalls/n, s.prompt/n, s.output/n, duration(s.seconds/n), ends(s.ends))
	}
	b.WriteString("\nA task's columns after Resolved are means per attempt. Cost is what nodwyn recorded: the provider's, or estimated from configured prices; `?` is none known.\n")
	return b.String()
}

// compare is the A/B report: each task both arms attempted, the arms'
// resolved rates side by side, the tasks where they differ counted for
// each, and an exact two-sided sign test on those, with the cost and
// effort of each arm over the same tasks.
func compare(a, b []result) string {
	var out strings.Builder
	if len(a) == 0 || len(b) == 0 {
		return "Nothing to compare: an arm has no attempts.\n"
	}
	nameA, nameB := a[0].Label, b[0].Label
	if nameA == nameB {
		nameA, nameB = nameA+" (A)", nameB+" (B)"
	}
	orderA, statsA := byTask(a)
	_, statsB := byTask(b)
	fmt.Fprintf(&out, "# %s against %s\n\n", nameB, nameA)
	fmt.Fprintf(&out, "| Task | %s | %s |\n|---|---|---|\n", nameA, nameB)
	var paired, aBetter, bBetter, resA, resB, gradA, gradB int
	var sumA, sumB taskStats
	for _, task := range orderA {
		sa, sb := statsA[task], statsB[task]
		if sb == nil || sa.graded == 0 || sb.graded == 0 {
			continue
		}
		paired++
		resA += sa.resolved
		resB += sb.resolved
		gradA += sa.graded
		gradB += sb.graded
		for _, p := range []struct {
			sum *taskStats
			s   *taskStats
		}{{&sumA, sa}, {&sumB, sb}} {
			p.sum.attempts += p.s.attempts
			p.sum.cost += p.s.cost
			p.sum.costKnown += p.s.costKnown
			p.sum.requests += p.s.requests
			p.sum.toolCalls += p.s.toolCalls
			p.sum.prompt += p.s.prompt
			p.sum.output += p.s.output
			p.sum.seconds += p.s.seconds
		}
		mark := ""
		switch {
		case sa.rate() > sb.rate():
			aBetter++
			mark = " ◀"
		case sb.rate() > sa.rate():
			bBetter++
			mark = " ▶"
		}
		fmt.Fprintf(&out, "| %s%s | %d/%d | %d/%d |\n", task, mark, sa.resolved, sa.graded, sb.resolved, sb.graded)
	}
	if paired == 0 {
		return out.String() + "\nNo task was graded in both arms.\n"
	}
	fmt.Fprintf(&out, "\n%d tasks graded in both. Resolved: %s %d/%d (%s), %s %d/%d (%s).\n", paired, nameA, resA, gradA, percent(resA, gradA), nameB, resB, gradB, percent(resB, gradB))
	fmt.Fprintf(&out, "Tasks where one arm resolved more often: %s %d, %s %d; exact two-sided sign test p = %.3g.\n\n", nameA, aBetter, nameB, bBetter, signTest(aBetter, bBetter))
	fmt.Fprintf(&out, "| Per attempt | %s | %s | Change |\n|---|---|---|---|\n", nameA, nameB)
	row := func(name string, x, y float64, format string) {
		change := "–"
		if x != 0 {
			change = fmt.Sprintf("%+.0f%%", 100*(y-x)/x)
		}
		fmt.Fprintf(&out, "| %s | "+format+" | "+format+" | %s |\n", name, x, y, change)
	}
	if sumA.costKnown > 0 && sumB.costKnown > 0 {
		row("Cost (USD)", sumA.cost/float64(sumA.costKnown), sumB.cost/float64(sumB.costKnown), "%.4f")
	}
	na, nb := float64(sumA.attempts), float64(sumB.attempts)
	row("Requests", sumA.requests/na, sumB.requests/nb, "%.1f")
	row("Tool calls", sumA.toolCalls/na, sumB.toolCalls/nb, "%.1f")
	row("Prompt tokens", sumA.prompt/na, sumB.prompt/nb, "%.0f")
	row("Output tokens", sumA.output/na, sumB.output/nb, "%.0f")
	row("Seconds", sumA.seconds/na, sumB.seconds/nb, "%.0f")
	out.WriteString("\n◀ and ▶ mark the tasks the left or right arm resolved more often. A task's rate is its resolved attempts over its graded ones; the sign test counts tasks, not attempts, so replicates make each task's rate steadier without counting it twice.\n")
	return out.String()
}

// signTest is the exact two-sided sign test's p-value for a and b
// successes of each side among the a+b pairs that differ.
func signTest(a, b int) float64 {
	n := a + b
	if n == 0 {
		return 1
	}
	k := min(a, b)
	tailSum := new(big.Int)
	for i := 0; i <= k; i++ {
		tailSum.Add(tailSum, new(big.Int).Binomial(int64(n), int64(i)))
	}
	p, _ := new(big.Rat).SetFrac(new(big.Int).Mul(tailSum, big.NewInt(2)), new(big.Int).Lsh(big.NewInt(1), uint(n))).Float64()
	return math.Min(1, p)
}

func percent(a, b int) string {
	if b == 0 {
		return "–"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(a)/float64(b))
}

// money is a cost known for known of attempts: "?" when none, a floor
// marked "≥" when only some.
func money(cost float64, known, attempts int) string {
	switch {
	case known == 0:
		return "?"
	case known < attempts:
		return fmt.Sprintf("≥ $%.4f", cost)
	}
	return fmt.Sprintf("$%.4f", cost)
}

func duration(seconds float64) string {
	switch {
	case seconds >= 3600:
		return fmt.Sprintf("%.1f h", seconds/3600)
	case seconds >= 60:
		return fmt.Sprintf("%.1f min", seconds/60)
	}
	return fmt.Sprintf("%.0f s", seconds)
}

func ends(m map[string]int) string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}
