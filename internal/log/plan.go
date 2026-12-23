package log

import (
	"slices"
	"strings"
)

// Plan is a plan as the events since it was recorded leave it: its text, and
// the latest mark of each step. The zero Plan is none. Whose events are
// folded in says whose plan it is: a turn's, a run's, or the one turns that
// did not finish left to the next.
type Plan struct {
	Text  string
	marks map[int]PlanStep
}

// Observe folds ev in: a gate.plan (Record) or a plan.step (Mark). Any other
// event says nothing of a plan.
func (p *Plan) Observe(ev Event) {
	switch ev.Kind {
	case KindGatePlan:
		var g GatePlan
		if ev.Decode(&g) == nil {
			p.Record(g)
		}
	case KindPlanStep:
		var m PlanStep
		if ev.Decode(&m) == nil {
			p.Mark(m)
		}
	}
}

// Record puts g's plan in place of the one before, with the marks g carries.
// An outcome with no plan leaves the one there is.
func (p *Plan) Record(g GatePlan) {
	if strings.TrimSpace(g.Plan) == "" {
		return
	}
	*p = Plan{Text: g.Plan, marks: map[int]PlanStep{}}
	for _, m := range g.Marks {
		p.marks[m.Step] = m
	}
}

// Mark marks a step, in place of an earlier mark of it. With no plan there
// is nothing to mark.
func (p *Plan) Mark(m PlanStep) {
	if p.Text != "" {
		p.marks[m.Step] = m
	}
}

// Steps are the plan's steps, as GatePlan reads them.
func (p Plan) Steps() []string { return GatePlan{Plan: p.Text}.Steps() }

// Marks are the marks, one per marked step, in step order.
func (p Plan) Marks() []PlanStep {
	var out []PlanStep
	for _, m := range p.marks {
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b PlanStep) int { return a.Step - b.Step })
	return out
}

// Marked is step n's mark, if it has one. Steps are numbered from 1.
func (p Plan) Marked(n int) (PlanStep, bool) {
	m, ok := p.marks[n]
	return m, ok
}

// Next is the first step with no mark, 0 when every step has one.
func (p Plan) Next() int {
	for i := range p.Steps() {
		if _, ok := p.marks[i+1]; !ok {
			return i + 1
		}
	}
	return 0
}

// Finished says whether the turn ran to its end: not when an error, a limit
// or the person's Stop ended it. One that says nothing is from an older log,
// and did.
func (t TurnEnd) Finished() bool {
	switch t.Outcome {
	case "error", "stopped", "hard_budget", "spend_limit", "canceled":
		return false
	}
	return true
}
