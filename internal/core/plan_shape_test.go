package core

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/log"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// planWriteTurns runs one turn per element of turns, each the plans the
// model writes in that turn, one plan-write call per round, then a reply
// that ends it. It returns the answers in call order and the plans the
// log recorded.
func planWriteTurns(t *testing.T, turns ...[]string) ([]string, []log.GatePlan) {
	t.Helper()
	var script []fake.Turn
	var ids []string
	for i, plans := range turns {
		for j, plan := range plans {
			id := string(rune('a'+i)) + string(rune('0'+j))
			ids = append(ids, id)
			script = append(script, fake.Turn{ToolCalls: []fake.ToolCall{planWriteCall(id, plan)}})
		}
		script = append(script, fake.Turn{Content: "done"})
	}
	r := judgedRig(t, nil, "", script...)
	for range turns {
		if e := r.turn("change main.go"); e != "" {
			t.Fatal(e)
		}
	}
	evs, err := log.Read(bytes.NewReader(r.logb.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{}
	for _, ev := range evs {
		if ev.Kind == log.KindToolResult {
			var tr log.ToolResult
			ev.Decode(&tr)
			answers[tr.ID] = tr.Value + tr.Error
		}
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = answers[id]
	}
	return out, r.gatePlans()
}

// A plan is recorded as the model wrote it, in plain steps, the first time. A
// plan of work without code has no test and no document to name, and until
// 2026-12-21 it was turned down twice for having neither (ADR 32, amended).
func TestAPlanInPlainStepsIsRecordedAtOnce(t *testing.T) {
	t.Parallel()
	answers, plans := planWriteTurns(t, []string{"1. List the invoices — by supplier.\n2. Add up each supplier's total.\n3. Compare the totals with the bank statement."})
	if len(plans) != 1 || !strings.Contains(plans[0].Plan, "bank statement") {
		t.Fatalf("plans recorded: %+v", plans)
	}
	if len(answers) != 1 || !strings.HasPrefix(answers[0], "Plan recorded: 3 steps.") {
		t.Fatalf("plan-write answered %q", answers)
	}
}
