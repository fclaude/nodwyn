package log

import (
	"bytes"
	"reflect"
	"testing"
)

// A plan replaces the one before it and brings the marks it carries; a mark
// replaces the step's earlier one, and marks nothing where there is no plan.
func TestAPlanIsTheLatestWithItsMarks(t *testing.T) {
	var buf bytes.Buffer
	w := New(&buf, "s")
	var plan Plan
	observe := func(kind Kind, payload any) {
		t.Helper()
		ev, err := w.Append(kind, payload)
		if err != nil {
			t.Fatal(err)
		}
		plan.Observe(ev)
	}
	done := func(n int) PlanStep { return PlanStep{Step: n, Of: 2, State: "done"} }
	observe(KindPlanStep, done(1))
	if plan.Text != "" || plan.Marks() != nil || plan.Next() != 0 || len(plan.Steps()) != 0 {
		t.Fatalf("a mark with no plan: %+v", plan)
	}
	observe(KindGatePlan, GatePlan{Plan: "1. read\n2. edit"})
	observe(KindPlanStep, done(2))
	observe(KindPlanStep, PlanStep{Step: 2, Of: 2, State: "skipped", Note: "not needed"})
	observe(KindGatePlan, GatePlan{Noul: "proceed"}) // an outcome with no plan
	if m, ok := plan.Marked(2); !ok || m.State != "skipped" || plan.Next() != 1 {
		t.Fatalf("step 2 %+v %v, next %d", m, ok, plan.Next())
	}
	observe(KindGatePlan, GatePlan{Plan: "1. read\n2. test", Marks: []PlanStep{done(2), done(1)}})
	if got := plan.Marks(); !reflect.DeepEqual(got, []PlanStep{done(1), done(2)}) || plan.Next() != 0 {
		t.Fatalf("carried marks %+v, next %d", got, plan.Next())
	}
}
