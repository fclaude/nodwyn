package core

import (
	"strings"
	"testing"

	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// failingTests prints what go test prints for a test that failed.
func failingTest(id, name string, n int) fake.Turn {
	return shell(id, "echo '--- FAIL: "+name+" (0.00s)'; echo FAIL; exit 1 # go test ./calc/ -run "+string(rune('a'+n)))
}

// Runs that fail with a test failing are runs of tests: six in a row are not
// "test commands that did not run successfully", the way out for a broken
// environment. On 855e90e7 six revert experiments in a row were told so
// (ADR 32, amended 2026-10-16, the original tests).
func TestFailingTestsAreNotCommandsThatDidNotRun(t *testing.T) {
	t.Parallel()
	turns := []fake.Turn{writeFile("w")}
	for i := 0; i < 6; i++ {
		turns = append(turns, failingTest("t"+string(rune('a'+i)), "TestScratchSearch", i))
	}
	turns = append(turns, fake.Turn{Content: "done"}) // ends
	r := unattendedRig(t, turns...)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 8 {
		t.Fatalf("%d requests, want 8", len(r.srv.Requests))
	}
	if n := requestsMention(r, "did not run successfully"); n != 0 {
		t.Fatalf("%d requests said the tests did not run, after runs that failed tests", n)
	}
}

// A failing run after an edit that took a part of the model's own change out
// is a revert experiment, expected to fail, though its output names no test
// (the run was cut with tail, or the package did not build without the
// part). Runs of them in a row are no sign that tests do not run. The way out
// is offered after two failures in these tests, not six, to keep them short:
// they ran for over a minute under make accept's load once.
const (
	twoUnrunnable = "(set! unrunnable-after 2)\n"
	grownCalc     = "package calc\n\nfunc evalOr(p string) string { return p }\n\nfunc Root(p string) string { return evalOr(p) }\n\nfunc A() int { return 1 }\n\nfunc B() int { return 2 }\n"
	shrunkCalc    = "package calc\n\nfunc evalOr(p string) string { return p }\n\nfunc Root(p string) string { return evalOr(p) }\n\nfunc A() int { return 1 }\n"
)

func TestRevertExperimentsAreNotCommandsThatDidNotRun(t *testing.T) {
	t.Parallel()
	turns := []fake.Turn{write("g", "calc/calc.go", grownCalc), shell("first", "true # go test ./calc/")}
	for i := 0; i < 2; i++ {
		id := string(rune('a' + i))
		turns = append(turns,
			write("s"+id, "calc/calc.go", shrunkCalc), // the part taken out
			shell("t"+id, "exit 1 # go test ./calc/ -run Case"+id),
			write("r"+id, "calc/calc.go", grownCalc), // and put back
		)
	}
	turns = append(turns, shell("ok", "true # go test ./calc/"),
		fake.Turn{Content: "done"},                                  // the review: the check passes without the new functions
		fake.Turn{Content: "A and B are the change; no check yet."}) // and ends
	r := trustedRigIn(t, goRepo(t), twoUnrunnable, turns...)
	if e := r.turn("add A and B"); e != "" {
		t.Fatal(e)
	}
	if n := requestsMention(r, "did not run successfully"); n != 0 {
		t.Fatalf("%d requests said the tests did not run, after revert experiments", n)
	}
}

// Edits that add to the change, each followed by a run that fails without a
// sign that tests ran, are what the way out is for: they count as before.
func TestGrowingEditsFollowedByFailingRunsStillCountAsUnrunnable(t *testing.T) {
	t.Parallel()
	turns := []fake.Turn{write("g", "calc/calc.go", shrunkCalc), shell("first", "true # go test ./calc/")}
	body := shrunkCalc
	for i := 0; i < 2; i++ {
		body += "\nfunc C" + string(rune('a'+i)) + "() int { return 3 }\n" // the change only grows
		turns = append(turns, write("w"+string(rune('a'+i)), "calc/calc.go", body), shell("t"+string(rune('a'+i)), "exit 4 # go test ./calc/ -run Case"+string(rune('a'+i))))
	}
	turns = append(turns, fake.Turn{Content: "The tests cannot run here; the change is unverified."})
	r := trustedRigIn(t, goRepo(t), twoUnrunnable, turns...)
	if e := r.turn("add A and B"); e != "" {
		t.Fatal(e)
	}
	if n := requestsMention(r, "did not run successfully"); n != 1 {
		t.Fatalf("%d requests said the tests did not run, want 1", n)
	}
}

// A write outside the repository, after the turn has run something, is a
// refused call the model reads, not the end of the turn. The harness measured
// the size of the change an edit call would write (edit-sizes) with its own
// git-diff of the path, and the guard denied that call, which a strategy
// cannot catch: SWE-bench's django-11400 ended with `[turn.end] error: denied:
// path /tmp/check_order.py is outside the repository` at its first write to
// /tmp after a run (ADR 32, amended 2026-10-16).
func TestAWriteOutsideTheRepositoryAfterARunIsARefusedCall(t *testing.T) {
	t.Parallel()
	const changed = "package calc\n\nfunc evalOr(p string) string { return p }\n\nfunc Root(p string) string { return evalOr(p) + \"x\" }\n"
	r := reviewedRigIn(t, goRepo(t),
		shell("a", "true # go test ./calc/"),
		write("t", "/var/tmp/nodwyn-outside-check.py", "print(1)\n"),
		write("w", "calc/calc.go", changed),
		shellArgs("b", "bash", "-c", "grep -q 'evalOr(p) + \"x\"' calc/calc.go # go test ./calc/"),
		fake.Turn{Content: "done"},
		fake.Turn{Content: "Root adds the x; the check covers it."},
	)
	if e := r.turn("make Root add an x to its path"); strings.Contains(e, "denied") {
		t.Fatalf("the turn ended on the refused write: %s", e)
	}
	if got := r.results()["t"]; !strings.Contains(got, "is outside the repository") {
		t.Fatalf("the model was not told the write is outside the repository: %q", got)
	}
}

// The loop reads a run's output for passing tests and failing ones in every
// ecosystem, not Go's alone: a Python run piped through tail was no run that
// passed because only go test's lines counted (ADR 32, amended 2026-10-16).
func TestRunOutputIsReadForEveryEcosystem(t *testing.T) {
	t.Parallel()
	r := newRig(t, true)
	for src, want := range map[string]string{
		// passing lines
		`(length (passing-lines "collected 5 items\n..... [100%]\n===== 5 passed in 0.12s ====="))`: `1`,
		`(length (passing-lines "5 passed, 1 warning in 0.12s"))`:                                   `1`,
		`(length (passing-lines "Ran 3 tests in 0.001s\n\nOK"))`:                                    `1`,
		`(length (passing-lines "test result: ok. 4 passed; 0 failed; 0 ignored"))`:                 `1`,
		`(length (passing-lines "Tests:       3 passed, 3 total"))`:                                 `1`,
		`(length (passing-lines "3 examples, 0 failures"))`:                                         `1`,
		`(length (passing-lines "--- PASS: TestX (0.00s)\nok  \texample.com/m\t0.01s"))`:            `2`,
		`(length (passing-lines "2 failed, 3 passed in 0.5s"))`:                                     `0`,
		`(length (passing-lines "nothing to see"))`:                                                 `0`,
		// failures named
		`(failure-names "FAILED tests/test_a.py::test_x - why\nFAIL: test_one (test_calc.CalcTest.test_one)")`: `("tests/test_a.py::test_x" "test_one (test_calc.CalcTest.test_one)")`,
		`(failure-names "test calc::subs ... FAILED\nrspec ./spec/calc_spec.rb:12 # Calc adds")`:               `("calc::subs" "./spec/calc_spec.rb:12")`,
		`(failure-names "  ● Calc › adds two numbers")`:                                                        `("Calc › adds two numbers")`,
	} {
		v, err := r.s.Eval(t.Context(), src)
		if err != nil {
			t.Fatal(src, err)
		}
		if got := v.String(); got != want {
			t.Errorf("%s = %s, want %s", src, got, want)
		}
	}
}
