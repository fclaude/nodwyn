package core

import (
	"strings"
	"testing"
)

// What the default prompts and loop ask when a change meets an existing test
// (ADR 32, amended 2026-10-16). On commit-bench's Muse runs the wrong side of
// a failing existing test lost two tasks: 94f5cac4 rewrote the row
// `(fs-read "big.txt" 1 0)` "count must be at least 1" to suit a behaviour
// the request never stated, and 855e90e7 added an untested skip to the
// denylist's code instead of fixing the test.

// Both system prompts carry the rule on a failing existing test: decide
// which side is wrong before editing either, the old expectation stands
// unless the request names the new behaviour, no conditional skip in
// production code to make an old test pass, and a test for each side of a
// branch the request asks for, not of one added for any other reason. The
// earlier wording, "a branch you add gets a test for each side", led 855e90e7
// to add a test that pinned its skip (ADR 32, amended 2026-10-16, the
// original tests).
func TestThePromptsDecideWhichSideOfAFailingTestIsWrong(t *testing.T) {
	t.Parallel()
	for name, sys := range map[string]string{
		"unattended":  unattendedRigIn(t, codeRepo(t)).s.loop.WindowContext().System,
		"interactive": newRig(t, true).s.loop.WindowContext().System,
	} {
		for _, want := range []string{
			"When an existing test fails after your change, decide which side is wrong before you edit either.",
			"The old expectation stands unless the request names the new behaviour for that input or case",
			"Never add a conditional skip or exception to production code (least of all in a guard or denylist) to make an old test pass unless the request asks for it",
			"if the test's setup contradicts what the request names, fix the setup (a fixture is setup; its assertions are not)",
			"A branch the request asks for gets a test for each side of it; a branch you add for any other reason is not tested into place: delete it.",
		} {
			if !strings.Contains(sys, want) {
				t.Errorf("the %s prompt lacks %q", name, want)
			}
		}
		if strings.Contains(sys, "A branch you add gets a test for each side of it.") {
			t.Errorf("the %s prompt still asks for a test of every branch you add", name)
		}
	}
}

// A test file is told by its name or its folder, and a source file, whose
// directory the finish review reads as one the change touches, is one with a
// source extension that is no test.
func TestTestFilesAndSourceFilesAreToldApart(t *testing.T) {
	t.Parallel()
	r := newRig(t, true)
	for src, want := range map[string]string{
		`(map test-file-path? '("calc/calc_test.go" "tests/helpers.py" "pkg/test_x.py" "pkg/x_test.py" "web/a.test.js" "web/a.spec.ts" "src/calc.go" "src/inspect.go" "docs/testing.md" "main.go"))`: "(#t #t #t #t #t #t #f #f #f #f)",
		`(map source-path? '("src/calc.go" "calc/calc_test.go" "web/a.js" "web/a.test.js" "README.md" "Makefile" "pkg/test_x.py"))`:                                                                  "(#t #f #t #f #f #f #f)",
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
