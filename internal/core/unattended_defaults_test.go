package core

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// unattendedRig is a --yolo session: nobody approves its calls.
func unattendedRig(t *testing.T, turns ...fake.Turn) *rig {
	t.Helper()
	return unattendedRigIn(t, t.TempDir(), turns...)
}

// unattendedRigIn is unattendedRig on a repository made beforehand.
func unattendedRigIn(t *testing.T, repo string, turns ...fake.Turn) *rig {
	t.Helper()
	srv := fake.NewT(t, turns...)
	t.Cleanup(srv.Close)
	logb := &logbuf.Buffer{}
	s, err := New(Options{Config: config.Default(), Repo: repo, Provider: llm.NewOllama(srv.URL), AutoApprove: true, LogWriter: logb, InitFile: fullLoopInit(t)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &rig{t: t, s: s, srv: srv, repo: repo, logb: logb}
}

// reviewedRigIn is unattendedRigIn whose turns a person reads before anything
// else happens, as a chat's or a checkpointed run's are: the finish review is
// made only then (ADR 32, amended 2026-12-20), and nobody is asked to approve
// a call, so the tests of the review need no answers.
func reviewedRigIn(t *testing.T, repo string, turns ...fake.Turn) *rig {
	t.Helper()
	srv := fake.NewT(t, turns...)
	t.Cleanup(srv.Close)
	logb := &logbuf.Buffer{}
	init := filepath.Join(t.TempDir(), "init.scm")
	if err := os.WriteFile(init, []byte(fullLoop+"(define (reviewed?) #t)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Config: config.Default(), Repo: repo, Provider: llm.NewOllama(srv.URL), AutoApprove: true, LogWriter: logb, InitFile: init})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &rig{t: t, s: s, srv: srv, repo: repo, logb: logb}
}

func shell(id, script string) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []string{"-c", script}}}}}
}

func writeFile(id string) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "fs-write", Args: map[string]any{"path": "fix.txt", "content": "x\n"}}}}
}

// lastMessage is the last message of request i. A request the loop never
// made fails the test that asked for it rather than panicking, which would
// end the package's run and hide every later test's result.
func lastMessage(r *rig, i int) string {
	r.t.Helper()
	if i < 0 || i >= len(r.srv.Requests) {
		r.t.Fatalf("request %d was never made: %d requests", i, len(r.srv.Requests))
	}
	msgs := requestMessages(r.t, r.srv.Requests[i])
	return msgs[len(msgs)-1].Content
}

// A failing run before the last edit says nothing about the change as it
// now is: only the runs after the last edit count. This holds without the
// failing-run reminder too, and is here so the reminder does not nag.
func TestAFailingRunBeforeTheLastEditIsNotTold(t *testing.T) {
	t.Parallel()
	r := unattendedRig(t,
		writeFile("w"),
		shell("t1", "false # go test ./..."),
		write("w2", "fix.txt", "y\n"),
		shell("t2", "true # go test ./..."),
		fake.Turn{Content: "done"},
	)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 5 {
		t.Fatalf("%d requests, want 5", len(r.srv.Requests))
	}
}

func shellArgs(id, cmd string, args ...string) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "shell-exec", Args: map[string]any{"cmd": cmd, "args": args}}}}
}

func write(id, path, content string) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "fs-write", Args: map[string]any{"path": path, "content": content}}}}
}

// gitWorkTree is a git repository with tracked.txt committed and notes.txt
// left untracked, as a user's work tree may be.
func gitWorkTree(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo := t.TempDir()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	os.WriteFile(filepath.Join(repo, "tracked.txt"), []byte("one\n"), 0o644)
	run("add", "tracked.txt")
	run("-c", "commit.gpgsign=false", "commit", "-q", "-m", "first")
	os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("mine\n"), 0o644)
	return repo
}

// The check script lives in the scratch directory: writing it is not a
// change, so a turn that wrote only the check is told nothing changed.
func TestCheckScriptIsATestNotAChange(t *testing.T) {
	t.Parallel()
	r := unattendedRig(t,
		write("c", "$TMPDIR/check.sh", "exit 1\n"), // the check, failing
		fake.Turn{Content: "done"},                 // nothing changed yet: reminded
		writeFile("w"),                             // a change
		shellArgs("t", "bash", "$TMPDIR/check.sh"), // the check, after the change
		fake.Turn{Content: "done"},                 // ends
	)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 5 {
		t.Fatalf("%d requests, want 5; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if !strings.Contains(lastMessage(r, 2), "No file has changed.") {
		t.Fatalf("a write to $TMPDIR counted as a change: %q", lastMessage(r, 2))
	}
}

// A check fails until the work is done: its failing runs are not test
// commands that cannot run, so they never offer the way out.
func TestFailingCheckRunsAreNotUnrunnable(t *testing.T) {
	t.Parallel()
	turns := []fake.Turn{write("c", "$TMPDIR/check.sh", "exit 1\n"), writeFile("w")}
	for i := 0; i < 6; i++ {
		turns = append(turns, shellArgs("t"+string(rune('a'+i)), "bash", "$TMPDIR/check.sh", string(rune('a'+i))))
	}
	turns = append(turns, fake.Turn{Content: "done"}) // ends
	r := unattendedRig(t, turns...)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 9 {
		t.Fatalf("%d requests, want 9", len(r.srv.Requests))
	}
	for i := range r.srv.Requests {
		if strings.Contains(lastMessage(r, i), "did not run successfully") {
			t.Fatalf("request %d offered the way out for a failing check", i)
		}
	}
}

// In a git work tree git says what changed: a write that changes nothing
// is no change, nor is a file a run leaves behind, and an edit through the
// shell is one.
func TestGitSaysWhatChanged(t *testing.T) {
	t.Parallel()
	r := reviewedRigIn(t, gitWorkTree(t),
		write("same", "tracked.txt", "one\n"), // the same content: no change
		shell("o", "touch run.log"),           // a run's leftover: no change
		fake.Turn{Content: "done"},            // reminded
		shell("e", "echo two >> tracked.txt"), // a change, through the shell
		shell("t", "true # go test ./..."),    // a test run after it
		fake.Turn{Content: "done"},            // ends
	)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 6 {
		t.Fatalf("%d requests, want 6; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if !strings.Contains(lastMessage(r, 3), "No file has changed.") {
		t.Fatalf("no change counted as one: %q", lastMessage(r, 3))
	}
}

// An edit to a file git showed before the turn leaves the status as it was;
// the edit still counts, and the file is not new.
func TestEditToAFileGitShowedIsAChange(t *testing.T) {
	t.Parallel()
	r := unattendedRigIn(t, gitWorkTree(t),
		write("w", "notes.txt", "mine, edited\n"), // untracked before the turn
		shell("t", "true # pytest"),
		fake.Turn{Content: "done"}, // ends
	)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 3 {
		t.Fatalf("%d requests, want 3; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
}

// Test commands that keep failing to run get one way out: report the change
// as unverified instead of spending the budget.
func TestUnrunnableTestsGetAWayOut(t *testing.T) {
	t.Parallel()
	turns := []fake.Turn{writeFile("w")}
	for i := 0; i < 6; i++ {
		// Different each time: the same call four times in a row is a
		// progress stop, a different guard.
		turns = append(turns, shell("t"+string(rune('a'+i)), "exit 4 # pytest -q -k case"+string(rune('a'+i))))
	}
	turns = append(turns, fake.Turn{Content: "The tests cannot run here; the change is unverified."})
	r := unattendedRig(t, turns...)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 8 || !strings.Contains(lastMessage(r, 7), "did not run successfully") {
		t.Fatalf("%d requests; last message %q", len(r.srv.Requests), lastMessage(r, 7))
	}
}

// Both system prompts ask for the calls that do not depend on each other in
// one reply: most models made one call a reply in the local sessions (1.2 to
// 1.4 for muse-spark, glm, qwen and deepseek), each reply sending the whole
// conversation again (ADR 32, amended 2026-10-05).
func TestThePromptsAskForIndependentCallsTogether(t *testing.T) {
	t.Parallel()
	const rule = "Calls that do not depend on each other go in the same reply"
	for name, sys := range map[string]string{
		"unattended":  unattendedRig(t).s.loop.WindowContext().System,
		"interactive": newRig(t, true).s.loop.WindowContext().System,
	} {
		if !strings.Contains(sys, rule) {
			t.Errorf("the %s prompt does not ask for independent calls together", name)
		}
	}
}

// Both prompts compare a failure with the unchanged code on a copy of the
// last commit, never with git stash: every worktree shares one stash, and a
// stash not popped, or popped onto other changes, loses work anywhere
// (ADR 32, amended 2026-10-05).
func TestThePromptsCompareWithACopyNotAStash(t *testing.T) {
	t.Parallel()
	for name, sys := range map[string]string{
		"unattended":  unattendedRigIn(t, codeRepo(t)).s.loop.WindowContext().System,
		"interactive": newRig(t, true).s.loop.WindowContext().System,
	} {
		if strings.Contains(sys, "git stash;") || !strings.Contains(sys, "git archive HEAD | tar -x -C") || !strings.Contains(sys, "Never use git stash for this") {
			t.Errorf("the %s prompt's comparison with the unchanged code:\n%s", name, sys)
		}
	}
}

// A request the code already answers ends unchanged once a check has run:
// on django-13513 every harness found the fix in place, and the no-change
// reminder sent all three nodwyn runs back to change something anyway (ADR
// 32, amended 2026-10-10). The way out is a check, so a turn that runs none
// is reminded again (TestUnreviewedTurnIsNotOfferedAWayOut).
func TestAnUnattendedTurnMayEndUnchangedAfterACheck(t *testing.T) {
	t.Parallel()
	r := newRig(t, true,
		fake.Turn{ToolCalls: []fake.ToolCall{planWriteCall("pw", "1. Check: the fix — confirm it is in place.")}}, // the model writes the plan
		fake.Turn{Content: "The fix is already there."},                                                           // nothing changed: reminded
		shell("t", "true # pytest tests/test_debug.py"),                                                           // the check the reminder asks for
		fake.Turn{Content: "The check passes on the unchanged code: nothing to change."},                          // ends
	)
	if err := r.s.SendPlanned("make the debug page show the cause"); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if len(r.srv.Requests) != 4 {
		t.Fatalf("%d requests, want 4; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if !strings.Contains(lastMessage(r, 2), "say what you ran that shows the code already does what is asked") {
		t.Fatalf("no-change reminder: %q", lastMessage(r, 2))
	}
}

// An exit that says no test ran is no failure: a program not found (127),
// as a missing flake8 at the end of a line whose tests had passed was
// (django-15161), or pytest given a path that does not exist (4), which
// cost scikit-learn-13124 35 calls after its work was done (ADR 32, amended
// 2026-10-10).
func TestAnExitThatRanNoTestsIsNoFailure(t *testing.T) {
	t.Parallel()
	r := unattendedRig(t,
		writeFile("w"),
		shell("t", "true # go test ./..."),
		shell("l", "exit 127 # go test ./... && flake8"),
		shell("p", "exit 4 # pytest tests/missing.py"),
		fake.Turn{Content: "done"}, // ends
	)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 5 {
		t.Fatalf("%d requests, want 5; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
}

// Both system prompts leave the plan's choices to the runs, ask for the
// evidence that decides a detail at the edit, and for a test that tells the
// fix from its nearest wrong version; the plan's author is not called one
// "who read the code", which a model quoted back to keep the plan's wrong
// choice (xarray-6599). The environment is found without listing folders
// outside the repository, and the comparison with the unchanged code runs
// the copy's code (ADR 32, amended 2026-10-10).
func TestThePromptsLeaveThePlansChoicesToTheRuns(t *testing.T) {
	t.Parallel()
	for name, sys := range map[string]string{
		"unattended":  unattendedRigIn(t, codeRepo(t)).s.loop.WindowContext().System,
		"interactive": newRig(t, true).s.loop.WindowContext().System,
	} {
		for _, want := range []string{
			"When a run contradicts your plan, the run wins",
			"Before an edit that settles a detail the request leaves open",
			"includes an input that tells it apart from the nearest wrong version",
			"the existing tests that encode the old behaviour the request changes",
			"Only those: an existing test of something the request does not mention is a constraint",
			"run your check once against the option you rejected too",
			"conda env list",
			"PYTHONPATH=$TMPDIR/base",
		} {
			if !strings.Contains(sys, want) {
				t.Errorf("the %s prompt lacks %q", name, want)
			}
		}
		for _, gone := range []string{"someone who read the code", "ls /opt/*/envs"} {
			if strings.Contains(sys, gone) {
				t.Errorf("the %s prompt still says %q", name, gone)
			}
		}
	}
}

// codeRepo is a git repository with calc.py committed, for the checks that
// look at code: check-without leaves documents such as tracked.txt alone.
func codeRepo(t *testing.T) string {
	t.Helper()
	repo := gitWorkTree(t)
	cmd := exec.Command("sh", "-c", "printf 'def one():\\n    return 1\\n\\n\\ndef two():\\n    return 2\\n' > calc.py && git add calc.py && git -c commit.gpgsign=false -c user.name=t -c user.email=t@t commit -q -m code")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return repo
}

// A test run in the background that exits after the last edit is a test run
// as shell-exec's is: the turn is not told it changed files after its last
// one (ADR 32, amended 2026-10-16).
func TestABackgroundTestRunIsATestRun(t *testing.T) {
	t.Parallel()
	r := unattendedRig(t,
		writeFile("w"),
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "s", Name: "shell-start", Args: map[string]any{"cmd": "sh", "args": []any{"-c", "sleep 2; true # go test ./..."}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "r", Name: "shell-read", Args: map[string]any{"id": "p1", "wait": 30}}}},
		fake.Turn{Content: "done"},
	)
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 4 {
		t.Fatalf("%d requests, want 4; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
}

// validationTools stands for the part of nodwyn's .nodwyn/init.scm that
// reminds a turn which changed files to validate: it compares the repository
// with validated-state, which only its validate tool sets.
const validationTools = `
(define validation-base (guard (e (else #f)) validation-base))
(define (validation-state)
  (list (filter (lambda (l) (string-prefix? "?? " l)) (or (git-state) '()))
        (guard (e (else "")) (format "~a" (git-diff "." #f (or validation-base "HEAD"))))))
(define validated-state (guard (e (else #f)) validated-state))
(define validate-base-agent-turn (or (guard (e (else #f)) validate-base-agent-turn) default-agent-turn))
(define (default-agent-turn request)
  (set! validation-base (guard (e (else #f)) (git-head)))
  (let ((before (validation-state)))
    (validate-base-agent-turn request)
    (let ((now (validation-state)))
      (when (and (not turn-stopping) (not (equal? now before)) (not (equal? now validated-state)))
        (add-message "You changed files in this turn and validate has not run since your last change.")
        (ask-model)))))
`

// A make validate run through the shell counts as the validate tool's run
// for a repository's own reminder: on commit-bench (A c97f9a41) "validate
// has not run" came twice right after make validate had run in the shell,
// and the harness runs against old snapshots whose init.scm it cannot change
// (ADR 32, amended 2026-10-15).
func TestAShellMakeValidateCountsAsValidated(t *testing.T) {
	t.Parallel()
	repo := gitWorkTree(t)
	cmd := exec.Command("sh", "-c", "printf 'validate:\\n\\t@echo \"validate: PASS (0 warnings)\"\\n' > Makefile && git add Makefile && git -c commit.gpgsign=false -c user.name=t -c user.email=t@t commit -q -m make")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	r := trustedRigIn(t, repo, validationTools,
		write("w", "tracked.txt", "two\n"),
		shellArgs("v", "bash", "-c", "make validate 2>&1 | tail -n 5"),
		fake.Turn{Content: "done: validate: PASS (0 warnings)"},
	)
	if e := r.turn("change tracked.txt"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 3 {
		t.Fatalf("%d requests, want 3; last message %q", len(r.srv.Requests), lastMessage(r, len(r.srv.Requests)-1))
	}
	if got := r.results()["v"]; got != "" {
		t.Fatalf("make validate failed: %s", got)
	}
}

// goRepo is a git repository with a Go package calc: Root calls the helper
// evalOr, and calc_test.go has a table of two cases.
func goRepo(t *testing.T) string {
	t.Helper()
	repo := gitWorkTree(t)
	for name, content := range map[string]string{
		"calc/calc.go":      "package calc\n\nfunc evalOr(p string) string { return p }\n\nfunc Root(p string) string { return evalOr(p) }\n",
		"calc/calc_test.go": "package calc\n\nvar cases = []string{\n\t\"a\",\n\t\"b\",\n}\n",
	} {
		if err := os.MkdirAll(filepath.Join(repo, filepath.Dir(name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-c", "git add calc && git -c commit.gpgsign=false -c user.name=t -c user.email=t@t commit -q -m calc")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return repo
}

// The loop says little to the model while it works, yet a script that read
// a file got the hint to call read-definition and fs-read, and a history
// search the hint to call second-look: tools the lean model is not offered.
// Neither hint exists since 2026-12-20, and neither is given.
func TestNoHintAtToolsWhileTheModelWorks(t *testing.T) {
	repo := gitWorkTree(t)
	srv := fake.NewT(t,
		shellArgs("r", "cat", "tracked.txt"),
		shellArgs("g", "git", "log", "--oneline"),
		fake.Turn{Content: "nothing to change"},
		fake.Turn{Content: "nothing to change"},
		fake.Turn{Content: "nothing to change"},
		fake.Turn{Content: "nothing to change"},
		fake.Turn{Content: "nothing to change"},
	)
	logb := &logbuf.Buffer{}
	s, err := New(Options{Config: config.Default(), Repo: repo, Provider: llm.NewOllama(srv.URL), AutoApprove: true, LogWriter: logb, Limits: &LimitsChoice{Limits: budget.Task{ToolCalls: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	r := &rig{t: t, s: s, srv: srv, repo: repo, logb: logb}
	r.turn("why does tracked.txt say one")
	results := ""
	for _, req := range srv.Requests {
		for _, m := range req.Messages {
			var msg struct{ Role, Content string }
			if json.Unmarshal(m, &msg) == nil && msg.Role == "tool" {
				results += msg.Content + "\n"
			}
		}
	}
	for _, hint := range []string{"[hint: read-definition", "[hint: searching the history"} {
		if strings.Contains(results, hint) {
			t.Errorf("%q given:\n%s", hint, results)
		}
	}
}

// trustedRigIn is unattendedRigIn on a repository whose .nodwyn/init.scm is
// init: a trusted repository's own tools, as nodwyn's registers validate,
// go-test and run-make.
func trustedRigIn(t *testing.T, repo, init string, turns ...fake.Turn) *rig {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, ".nodwyn"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".nodwyn", "init.scm"), []byte(fullLoop+init), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := fake.NewT(t, turns...)
	t.Cleanup(srv.Close)
	logb := &logbuf.Buffer{}
	s, err := newInitSession(Options{Config: config.Default(), Repo: repo, Provider: llm.NewOllama(srv.URL), AutoApprove: true, LogWriter: logb})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &rig{t: t, s: s, srv: srv, repo: repo, logb: logb}
}

// trustedTools stands for nodwyn's .nodwyn/init.scm: a go-test tool that
// answers as dev/go.scm's does ("exit N" and go test's output), and a
// validate tool that answers as make validate's background run reads, which
// init.scm also counts as a test call by its name.
const trustedTools = `
(register-tool "go-test"
  (lambda (pkg) "exit 0\nok  \tgithub.com/x/y/calc\t0.012s\n")
  '((doc . "Run the Go tests of a package.") (params . (("pkg" "string" "package pattern")))))
(register-tool "validate"
  (lambda () "validate: 2 changed files since 0123abcd (HEAD)\np1: exited 0 (make validate)\nPASS  gofmt                  1 changed Go files\nvalidate: PASS (0 warnings)\n")
  '((doc . "Run the repository's checks.") (params . ())))
(define validate-base-test-call? test-call?)
(define (test-call? call) (or (equal? (assoc-ref call 'name) "validate") (validate-base-test-call? call)))
`
