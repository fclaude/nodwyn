package core

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/log"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// plan-write checks a plan's shape before it records it (plan.scm): each
// step starts with its kind, there is a Change:, a Test: and a Docs: step,
// each Test: says why it fails on the unchanged code, and a Check: comes
// last (ADR 32, amended 2026-10-03).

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

// A plan with no Test: step is turned down, saying so, and not recorded.
func TestPlanWithoutATestStepIsTurnedDown(t *testing.T) {
	t.Parallel()
	answers, plans := planWriteTurns(t, []string{"1. Change: main.go main — print the greeting.\n2. Docs: none — no doc describes main.go.\n3. Check: go test ./..."})
	if len(plans) != 0 {
		t.Fatalf("recorded %+v", plans)
	}
	if !strings.HasPrefix(answers[0], "Plan not recorded") || !strings.Contains(answers[0], "There is no Test: step") {
		t.Fatalf("answer %q", answers[0])
	}
}

// A Test: step that does not say how its test fails today is turned down
// by its number, and so is a step without a kind.
func TestPlanWithAnUnexplainedTestIsTurnedDown(t *testing.T) {
	t.Parallel()
	answers, plans := planWriteTurns(t, []string{"1. Change: main.go main — print the greeting.\n" +
		"2. Test: main_test.go TestGreeting — main prints it.\n" +
		"3. Read main.go again\n" +
		"4. Docs: none — no doc describes main.go.\n" +
		"5. Check: go test ./..."})
	if len(plans) != 0 {
		t.Fatalf("recorded %+v", plans)
	}
	if !strings.Contains(answers[0], "Step 2 is a Test: step that does not say why its test fails on the unchanged code") ||
		!strings.Contains(answers[0], "Step 3 has no kind: start it with Change:, Test:, Docs: or Check:") ||
		strings.Contains(answers[0], "Step 1") || strings.Contains(answers[0], "There is no") {
		t.Fatalf("answer %q", answers[0])
	}
}

// A plan with no Docs: step, or one that does not end with a Check:, is
// turned down.
func TestPlanWithoutDocsOrACheckIsTurnedDown(t *testing.T) {
	t.Parallel()
	answers, plans := planWriteTurns(t, []string{
		"1. Change: main.go main — print the greeting.\n2. Test: main_test.go TestGreeting — main prints it; fails today: main prints nothing.\n3. Check: go test ./...",
		"1. Change: main.go main — print the greeting.\n2. Check: go test ./...\n3. Test: main_test.go TestGreeting — main prints it; fails today: main prints nothing.\n4. Docs: README.md — say what main prints.",
	})
	if len(plans) != 0 {
		t.Fatalf("recorded %+v", plans)
	}
	if !strings.Contains(answers[0], "There is no Docs: step") || strings.Contains(answers[0], "The last step") {
		t.Fatalf("no docs: %q", answers[0])
	}
	if !strings.Contains(answers[1], "The last step, 4, is not a Check: step") || strings.Contains(answers[1], "There is no") {
		t.Fatalf("no check last: %q", answers[1])
	}
}

// A step of a known kind that runs on past the console's title cap, with
// no short name before a dash, is turned down with the step's number, and
// so is a step whose name before its dash is that long. This fails on the
// unchanged code, which recorded the plan: it tests the short-name check.
func TestPlanWithoutShortNamesIsTurnedDown(t *testing.T) {
	t.Parallel()
	answers, plans := planWriteTurns(t, []string{"1. Change: read internal/frontend/rpc/workspaces.go, the desk state builder and the fields it puts in the desk state\n" +
		"2. Test: workspaces_test.go TestDeskStateNamesWorktree — the desk state names the worktree; fails today: it does not.\n" +
		"3. Docs: none — no doc describes the desk state.\n" +
		"4. Check: go build ./... && gofmt -l internal cmd test && go vet ./... && go test -race ./internal/frontend/rpc/",
		"1. Change: internal/frontend/rpc/workspaces.go readWorkspacesDeskState readWorkspacesDeskStateFields and the worktree resolver it consults through the repository layer — gather the desk state's fields.\n" +
			"2. Test: workspaces_test.go TestDeskStateNamesWorktree — the desk state names the worktree; fails today: it does not.\n" +
			"3. Docs: none — no doc describes the desk state.\n" +
			"4. Check: go test ./..."})
	if len(plans) != 0 {
		t.Fatalf("recorded %+v", plans)
	}
	for i := range answers {
		if !strings.HasPrefix(answers[i], "Plan not recorded") {
			t.Fatalf("attempt %d: %q", i+1, answers[i])
		}
		if !strings.Contains(answers[i], "Step 1 has no short name") ||
			strings.Contains(answers[i], "Step 2") || strings.Contains(answers[i], "Step 3") ||
			(i == 0 && strings.Contains(answers[i], "Step 4")) || (i == 1 && strings.Contains(answers[i], "Check:")) {
			t.Fatalf("attempt %d: %q", i+1, answers[i])
		}
	}
}

// A plan says it has no test or no doc to change with a "none" step, and
// that is accepted. This passes on the unchanged code too, which recorded
// any plan: it guards the exception.
func TestNoneStepsAreAccepted(t *testing.T) {
	t.Parallel()
	answers, plans := planWriteTurns(t, []string{"1. Change: README.md — fix the install command.\n2. **Test:** none — only docs change.\n3. Docs: none — README.md is the doc, changed in step 1.\n4. Check: git diff"})
	if len(plans) != 1 || answers[0] != "Plan recorded: 4 steps. It stays in front of you; the harness marks a step done when it sees its evidence (its file changed, its test passed after your last edit, its check passed): mark one with plan-step only to skip it, saying why, or when its evidence is something the harness cannot see." {
		t.Fatalf("plans %+v, answer %q", plans, answers[0])
	}
}

// After two refusals in a turn the third plan is recorded as written, with
// what it still lacks, so a model that cannot get the shape right is not
// kept from the work; the next turn checks again.
func TestThirdShapelessPlanIsRecorded(t *testing.T) {
	t.Parallel()
	shapeless := "1. read main.go\n2. edit it"
	answers, plans := planWriteTurns(t, []string{shapeless, shapeless, shapeless}, []string{shapeless})
	for i := 0; i < 2; i++ {
		if !strings.HasPrefix(answers[i], "Plan not recorded") {
			t.Fatalf("attempt %d: %q", i+1, answers[i])
		}
	}
	if !strings.HasPrefix(answers[2], "Plan recorded: 2 steps, as written") ||
		!strings.Contains(answers[2], "Still missing:\n- Step 1 has no kind") ||
		!strings.Contains(answers[2], "- There is no Test: step") || !strings.Contains(answers[2], "- The last step, 2, is not a Check: step") {
		t.Fatalf("third attempt: %q", answers[2])
	}
	if len(plans) != 1 || plans[0].Plan != shapeless || plans[0].Noul != "model" {
		t.Fatalf("plans %+v", plans)
	}
	if !strings.HasPrefix(answers[3], "Plan not recorded") {
		t.Fatalf("the next turn's first attempt: %q", answers[3])
	}
}

// plan-step marks a Test: step by its number, and the next unmarked step
// is named with its kind. This passes on the unchanged code too: it guards
// reading a plan whose steps start with a kind and a colon.
func TestPlanStepMarksATestStep(t *testing.T) {
	t.Parallel()
	r := judgedRig(t, nil, "",
		fake.Turn{ToolCalls: []fake.ToolCall{planWriteCall("w", shapedPlan)}},
		fake.Turn{ToolCalls: []fake.ToolCall{stepCall("a", 2, "done", "failed before the change, passes after")}},
		fake.Turn{ToolCalls: []fake.ToolCall{stepCall("b", 1, "done", "main prints it")}},
		fake.Turn{Content: "done"})
	if e := r.turn("change main.go"); e != "" {
		t.Fatal(e)
	}
	evs, err := log.Read(bytes.NewReader(r.logb.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	var marks []log.PlanStep
	answers := map[string]string{}
	for _, ev := range evs {
		switch ev.Kind {
		case log.KindPlanStep:
			var m log.PlanStep
			ev.Decode(&m)
			marks = append(marks, m)
		case log.KindToolResult:
			var tr log.ToolResult
			ev.Decode(&tr)
			answers[tr.ID] = tr.Value + tr.Error
		}
	}
	if len(marks) != 2 || marks[0] != (log.PlanStep{Step: 2, Of: 4, State: "done", Note: "failed before the change, passes after"}) {
		t.Fatalf("marks %+v", marks)
	}
	if answers["a"] != "Step 2 is done. Next unmarked: 1. Change: main.go main — print the greeting." ||
		answers["b"] != "Step 1 is done. Next unmarked: 3. Docs: none — no doc describes main.go." {
		t.Fatalf("answers %q", answers)
	}
}

// The planner is asked for behaviour, not code to type: it reads the code
// but cannot run it, and the model that follows its plan would go after a
// name it wrote from memory (ADR 32, amended 2026-10-06). The same shape
// goes into the revision prompt.
func TestThePlannerIsAskedForBehaviourNotCode(t *testing.T) {
	t.Parallel()
	r := newRig(t, true,
		fake.Turn{Content: "main.go declares package main."}, // the explorer
		fake.Turn{Content: "1. Edit main.go."},               // the planner
		fake.Turn{Content: "done"}, fake.Turn{Content: "done"}, fake.Turn{Content: "done"},
	)
	if err := r.s.SendPlanned("change main.go"); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if len(r.srv.Requests) < 2 {
		t.Fatalf("%d requests: the planner was not asked", len(r.srv.Requests))
	}
	if !strings.Contains(string(r.srv.Requests[1].Raw), "as behaviour, in which cases and with what result, not as code to type") {
		t.Fatalf("the planner's request does not ask for behaviour:\n%s", r.srv.Requests[1].Raw)
	}
}

// A name the request lists stays in the plan as the request spells it: the
// planner is told to keep one it thinks the code already has under another
// name, with a test of the request's spelling, and the main loop to show
// such a belief with a run. On commit-bench a planner read the request's
// session-id header as the X-Session-Id the code sent, planned the other two
// headers, and the change failed (ADR 32, amended 2026-10-16).
func TestTheRequestsNamesAreKeptAsSpelled(t *testing.T) {
	t.Parallel()
	r := newRig(t, true,
		fake.Turn{Content: "main.go declares package main."}, // the explorer
		fake.Turn{Content: "1. Edit main.go."},               // the planner
		fake.Turn{Content: "done"}, fake.Turn{Content: "done"}, fake.Turn{Content: "done"},
	)
	if err := r.s.SendPlanned("send the headers session-id and thread-id"); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if len(r.srv.Requests) < 3 {
		t.Fatalf("%d requests: the planner or the main loop was not asked", len(r.srv.Requests))
	}
	if planner := string(r.srv.Requests[1].Raw); !strings.Contains(planner, "spelled as the request spells it") || !strings.Contains(planner, "keep it in names anyway") {
		t.Fatalf("the planner's request does not keep the request's names:\n%s", planner)
	}
	if sys := r.s.loop.WindowContext().System; !strings.Contains(sys, "Take each name the request gives") {
		t.Fatalf("the system prompt lacks the rule on the request's names")
	}
}
