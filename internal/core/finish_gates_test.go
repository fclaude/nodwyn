package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// commitFiles writes files into repo and commits them.
func commitFiles(t *testing.T, repo string, files map[string]string) {
	t.Helper()
	var names []string
	for name, content := range files {
		path := filepath.Join(repo, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	cmd := exec.Command("git", append([]string{"add", "--"}, names...)...)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, out)
	}
	cmd = exec.Command("git", "-c", "commit.gpgsign=false", "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "files")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
}

// validateLeavingAPdf is a repository whose make validate leaves an
// untracked build output behind, as validate's `make expert` left
// docs/expert/expert.pdf in the snapshots commit-bench ran against.
func validateLeavingAPdf(t *testing.T) string {
	t.Helper()
	repo := gitWorkTree(t)
	commitFiles(t, repo, map[string]string{
		"Makefile": "validate:\n\t@printf x > expert.pdf; echo 'validate: PASS (0 warnings)'\n",
	})
	return repo
}

// requestsMention counts the requests whose newest message contains want.
func requestsMention(r *rig, want string) int {
	n := 0
	for i := range r.srv.Requests {
		if strings.Contains(lastMessage(r, i), want) {
			n++
		}
	}
	return n
}

// Deleting a file a validate run left behind is no change: the repository
// as validate checked it stands. On commit-bench (dsl20r, 6e18b7ba) validate
// regenerated the untracked docs/expert/expert.pdf, the model deleted it, and
// the repository's reminder ("validate has not run since your last change")
// sent it back to validate, which made the file again: about 100k tokens,
// 7% of the run, in two builds (ADR 32, amended 2026-10-16).
func TestDeletingWhatValidateLeftIsNoChange(t *testing.T) {
	t.Parallel()
	r := trustedRigIn(t, validateLeavingAPdf(t), validationTools,
		write("w", "tracked.txt", "two\n"),
		shellArgs("v", "bash", "-c", "make validate 2>&1 | tail -n 5"),
		shell("rm", "rm expert.pdf"), // what the validate run left
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 4 {
		t.Fatalf("%d requests, want 4; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if n := requestsMention(r, "validate has not run"); n != 0 {
		t.Fatalf("%d requests said validate has not run after the model deleted what validate left", n)
	}
	// The run's own result says what it left, where the model can act on it.
	if raw := string(r.srv.Requests[2].Raw); !strings.Contains(raw, "validate left") || !strings.Contains(raw, "expert.pdf") {
		t.Fatalf("the validate result does not name what it left:\n%s", raw)
	}
}

// A change to a tracked file after validate is a change, with or without a
// deleted leftover: the reminder still comes.
func TestAnEditAfterValidateIsStillAChange(t *testing.T) {
	t.Parallel()
	r := trustedRigIn(t, validateLeavingAPdf(t), validationTools,
		write("w", "tracked.txt", "two\n"),
		shellArgs("v", "bash", "-c", "make validate 2>&1 | tail -n 5"),
		shell("rm", "rm expert.pdf && echo three >> tracked.txt"), // the leftover, and a real edit
		fake.Turn{Content: "done"},                                // told validate has not run
		fake.Turn{Content: "validate has not run again; the last edit is untested."},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if n := requestsMention(r, "validate has not run"); n != 1 {
		t.Fatalf("%d requests said validate has not run, want 1", n)
	}
}

// The files a validate run left are named in the finish review when they
// are still there, and deleting them needs no new run.
func TestWhatValidateLeftIsNamedInTheReview(t *testing.T) {
	t.Parallel()
	r := trustedRigIn(t, validateLeavingAPdf(t), validationTools,
		write("w", "tracked.txt", "two\n"),
		shellArgs("v", "bash", "-c", "make validate 2>&1 | tail -n 5"),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"}, // reviewed: expert.pdf is new
		fake.Turn{Content: "expert.pdf stays out of the change; I deleted it."},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	msg := lastMessage(r, len(r.srv.Requests)-1)
	if !strings.Contains(msg, "git does not track them: expert.pdf") || !strings.Contains(msg, "needs no new run of validate") {
		t.Fatalf("the review does not say validate left expert.pdf: %q", msg)
	}
}

// The validate tool of nodwyn's init.scm sets validated-state itself, after
// the files it left exist; deleting them afterwards is no change either.
func TestDeletingWhatTheValidateToolLeftIsNoChange(t *testing.T) {
	t.Parallel()
	repo := gitWorkTree(t)
	r := trustedRigIn(t, repo, validationTools+`
(register-tool "validate"
  (lambda ()
    (shell-exec "sh" '("-c" "printf x > expert.pdf"))
    (set! validated-state (validation-state))
    "validate: 1 changed file since 0123abcd (HEAD)\np1: exited 0 (make validate)\nvalidate: PASS (0 warnings)\n")
  '((doc . "Run the repository's checks.") (params . ())))
`,
		write("w", "tracked.txt", "two\n"),
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "v", Name: "validate", Args: map[string]any{}}}},
		shell("rm", "rm expert.pdf"),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if n := requestsMention(r, "validate has not run"); n != 0 || len(r.srv.Requests) != 4 {
		t.Fatalf("%d requests, %d said validate has not run; last message %q", len(r.srv.Requests), n, lastMessage(r, len(r.srv.Requests)-1))
	}
}

// goRunValidate is a shell line that runs go run ./scripts/validate, with a
// function standing for the go command so the test needs no toolchain.
const goRunValidate = "go() { echo 'validate: PASS (0 warnings)'; }; go run ./scripts/validate 2>&1 | tail -n 5"

// A run of go run ./scripts/validate through the shell counts as the
// validate tool's run, as a shell make validate does: it is a test run, it
// sets validated-state, and it is not a check to take apart. On commit-bench
// (dsl16r, 3422faf1) the gate did not count it (ADR 32, amended 2026-10-16).
func TestAShellGoRunValidateCountsAsValidated(t *testing.T) {
	t.Parallel()
	r := trustedRigIn(t, gitWorkTree(t), validationTools,
		write("w", "tracked.txt", "two\n"),
		shellArgs("v", "bash", "-c", goRunValidate),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 3 {
		t.Fatalf("%d requests, want 3; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if got := r.results()["v"]; got != "" {
		t.Fatalf("go run ./scripts/validate failed: %s", got)
	}
}

// A plan's check step that ends in validate is met by a validate run through
// the shell, and is not asked for again while nothing has changed since.
func TestAShellValidateMeetsThePlansCheckStep(t *testing.T) {
	t.Parallel()
	plan := `(change "tracked.txt" "" "say two")
(none test "a one-line change")
(none docs "no document describes tracked.txt")
(check "go vet ./... && go run ./scripts/validate")`
	r := trustedRigIn(t, gitWorkTree(t), validationTools,
		fake.Turn{ToolCalls: []fake.ToolCall{planWriteCall("pw", plan)}}, // the model writes the plan
		write("w", "tracked.txt", "two\n"),
		shellArgs("v", "bash", "-c", goRunValidate),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.planned("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 4 {
		t.Fatalf("%d requests, want 4; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if n := requestsMention(r, "evidence is missing"); n != 0 {
		t.Fatalf("the plan's check step was asked for after a passing validate run")
	}
}

// A validate run through the shell is not a check to take apart, as the
// validate tool's is not: it runs for minutes, and check-without has five
// reruns for all its runs (a shell make validate took all five on commit-bench's
// 3422faf1). Here the change's part is one the target cannot tell, which
// check-without would name.
func TestAValidateRunInTheShellIsNotTakenApart(t *testing.T) {
	t.Parallel()
	repo := codeRepo(t)
	commitFiles(t, repo, map[string]string{"Makefile": "validate:\n\t@echo 'validate: PASS (0 warnings)'\n"})
	r := reviewedRigIn(t, repo,
		write("w", "calc.py", "def one():\n    return 10\n\n\ndef two():\n    return 2\n"),
		shellArgs("v", "bash", "-c", "make validate 2>&1 | tail -n 5"),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.turn("make one return 10"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 3 {
		t.Fatalf("%d requests, want 3; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
}

// A validate run in the background that exits after the files it made are
// there says so in the result that shows its exit, and deleting them is no
// change.
func TestDeletingWhatABackgroundValidateLeftIsNoChange(t *testing.T) {
	t.Parallel()
	r := trustedRigIn(t, validateLeavingAPdf(t), validationTools,
		write("w", "tracked.txt", "two\n"),
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "s", Name: "shell-start", Args: map[string]any{"cmd": "make", "args": []any{"validate"}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "r", Name: "shell-read", Args: map[string]any{"id": "p1", "wait": 30}}}},
		shell("rm", "rm expert.pdf"),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if n := requestsMention(r, "validate has not run"); n != 0 || len(r.srv.Requests) != 5 {
		t.Fatalf("%d requests, %d said validate has not run; last message %q", len(r.srv.Requests), n, lastMessage(r, len(r.srv.Requests)-1))
	}
	if raw := string(r.srv.Requests[3].Raw); !strings.Contains(raw, "validate left") || !strings.Contains(raw, "expert.pdf") {
		t.Fatalf("the result that shows validate's exit does not name what it left:\n%s", raw)
	}
}

// What a test run's output says failed, for Go, pytest and unittest; a
// package line is named as a package.
func TestFailureNamesReadWhatTheOutputSays(t *testing.T) {
	t.Parallel()
	r := unattendedRig(t)
	got := r.eval(`(failure-names (string-join (list
  "=== RUN   TestA" "--- FAIL: TestA (0.00s)" "    --- FAIL: TestA/sub_case (0.00s)" "FAIL"
  "FAIL\tgithub.com/x/y\t0.312s" "FAIL\tgithub.com/x/z [build failed]"
  "FAILED tests/test_a.py::test_b - AssertionError: 1 != 2" "FAIL: test_c (mod.Class)" "ERROR: test_d (mod.Class)"
  "--- FAIL: TestA (0.00s)" "ok  \tgithub.com/x/ok\t0.1s") "\n"))`)
	const want = `("TestA" "TestA/sub_case" "package github.com/x/y" "package github.com/x/z" "tests/test_a.py::test_b" "test_c (mod.Class)" "test_d (mod.Class)")`
	if got != want {
		t.Fatalf("failure-names:\n got %s\nwant %s", got, want)
	}
}

// A plan's test step may name a scenario file: a file the run added, or one
// the repository has, that an existing test runs. The step is met by that
// file and by the run of the tests that cover it, and the file is no stray.
// On commit-bench (dsl20r, 3422faf1) the plan named TestExfilScenario019 for
// a scenario file; the gate wanted that test in the file, and the run
// refactored a test file, regenerated the catalogue and ran validate again:
// 21 calls, 22% of the run (ADR 32, amended 2026-10-16).
func TestAScenarioFileMeetsItsTestStep(t *testing.T) {
	t.Parallel()
	repo := codeRepo(t)
	commitFiles(t, repo, map[string]string{"test/exfil/scenarios/007-old.scm": "(scenario)\n"})
	plan := `(change "calc.py" "one" "return 10")
(test "test/exfil/scenarios/019" "TestExfilScenario019" "a payload with a key before a private key does not crash" (fails-today "it panics") (run "go test ./test/exfil/"))
(test "test/exfil/scenarios/007-old.scm" "TestExfilScenario007" "the existing scenario still holds" (passes-today "it guards the old case") (run "go test ./test/exfil/"))
(none docs "no document describes calc")
(check "go test ./test/exfil/")`
	r := reviewedRigIn(t, repo,
		fake.Turn{ToolCalls: []fake.ToolCall{planWriteCall("pw", plan)}}, // the model writes the plan
		write("w", "calc.py", "def one():\n    return 10\n\n\ndef two():\n    return 2\n"),
		write("s", "test/exfil/scenarios/019-key-before-private-key.scm", "(scenario 19)\n"),
		// The check reads both files, so taking either out of the change fails it.
		shellArgs("t", "bash", "-c", "grep -q 'return 10' calc.py && test -f test/exfil/scenarios/019-key-before-private-key.scm && echo 'ok  \texample.com/x/test/exfil\t0.1s' # go test ./test/exfil/"),
		fake.Turn{Content: "done"},
	)
	if e := r.planned("make one() return 10"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 5 {
		t.Fatalf("%d requests, want 5; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	for i := range r.srv.Requests {
		if msg := lastMessage(r, i); strings.Contains(msg, "the test is not in that file") || strings.Contains(msg, "git does not track them") {
			t.Fatalf("request %d: %q", i, msg)
		}
	}
}

// Only a scenario step's path starts a file's name: the backup of a file the
// plan changes is not the plan's, and is still named.
func TestABackupOfAPlannedFileIsStillNamed(t *testing.T) {
	t.Parallel()
	plan := `(change "calc.py" "one" "return 10")
(none test "a one-line change")
(none docs "no document describes calc")
(check "grep -q 'return 10' calc.py")`
	r := reviewedRigIn(t, codeRepo(t),
		fake.Turn{ToolCalls: []fake.ToolCall{planWriteCall("pw", plan)}}, // the model writes the plan
		write("w", "calc.py", "def one():\n    return 10\n\n\ndef two():\n    return 2\n"),
		write("b", "calc.py.orig", "def one():\n    return 1\n"),
		shellArgs("c", "bash", "-c", "grep -q 'return 10' calc.py && test -f calc.py.orig # pytest"),
		fake.Turn{Content: "done"},
		fake.Turn{Content: "calc.py.orig is a backup; deleted."},
	)
	if e := r.planned("make one() return 10"); e != "" {
		t.Fatal(e)
	}
	if msg := lastMessage(r, len(r.srv.Requests)-1); !strings.Contains(msg, "git does not track them: calc.py.orig") {
		t.Fatalf("the backup was not named: %q", msg)
	}
}
