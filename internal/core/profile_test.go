package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// There is one default loop (ADR 32, amended 2026-12-19), the one the
// SWE-bench runs measured. A session nobody answers gets the short prompt and
// lean-tools, where they were measured; a session a person answers gets the
// interactive prompt and every tool.

const (
	leanPromptStart = "You are a coding agent working in the repository at "
	fullPromptStart = "You are nodwyn, a coding agent working inside the repository at "
)

// profileRig is a session in a repository with main.go, and init.scm in
// .nodwyn when init is not empty. adjust sets the session's options on top of
// the default configuration: AutoApprove for a session nobody approves,
// NoConfirm for one a person is there for.
func profileRig(t *testing.T, adjust func(*Options), init string, turns ...fake.Turn) *rig {
	t.Helper()
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return profileRigIn(t, repo, adjust, init, turns...)
}

func profileRigIn(t *testing.T, repo string, adjust func(*Options), init string, turns ...fake.Turn) *rig {
	t.Helper()
	if init != "" {
		if err := os.MkdirAll(filepath.Join(repo, ".nodwyn"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo, ".nodwyn", "init.scm"), []byte(init), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := fake.NewT(t, turns...)
	t.Cleanup(srv.Close)
	logb := &logbuf.Buffer{}
	o := Options{Config: config.Default(), Repo: repo, Version: "test", Provider: llm.NewOllama(srv.URL), LogWriter: logb}
	if adjust != nil {
		adjust(&o)
	}
	s, err := newInitSession(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &rig{t: t, s: s, srv: srv, repo: config.CanonicalPath(repo), logb: logb}
}

func unattendedOptions(o *Options) { o.AutoApprove = true }
func attendedOptions(o *Options)   { o.NoConfirm = true }

// toolCatalogue is the session's tools, by name.
func toolCatalogue(r *rig) []string {
	var names []string
	for _, tool := range r.s.loop.Tools() {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

// A session nobody approves has the short prompt that says nobody is
// watching, the control model offered shell-exec, fs-edit and the terminal's
// tools (since 2026-12-19, ADR 48 amended), and a turn that changed nothing
// told so once.
func TestAnUnattendedSessionHasTheLeanPromptAndTools(t *testing.T) {
	r := profileRig(t, unattendedOptions, "", fake.Turn{Content: "done"}, fake.Turn{Content: "done"})
	sys := r.s.loop.WindowContext().System
	if !strings.HasPrefix(sys, leanPromptStart+r.repo+", unattended: nobody approves or answers your calls.\n") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	if len(sys)-len(r.repo) > 1000 {
		t.Errorf("the lean prompt is %d bytes", len(sys))
	}
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 2 {
		t.Fatalf("%d requests, want 2: one, and one more after the single reminder", len(r.srv.Requests))
	}
	for i := range r.srv.Requests {
		if got := offeredTools(t, r, i); !slices.Equal(got, []string{"fs-edit", "shell-exec", "term-close", "term-keys", "term-open", "term-screen", "term-type", "term-wait"}) {
			t.Errorf("request %d offered %v, want fs-edit, shell-exec and the terminal's tools", i, got)
		}
	}
	if !strings.Contains(lastMessage(r, 1), "No file has changed. If the request needs a change, make it") {
		t.Errorf("a turn that changed nothing was not told so: %q", lastMessage(r, 1))
	}
	// The catalogue is the session's, and the lean tools are registered in it
	// for a project that names them in lean-tools.
	for _, name := range []string{"scheme", "outline", "tests-for", "fs-read"} {
		if !slices.Contains(toolCatalogue(r), name) {
			t.Errorf("the lean session's catalogue lacks %s: %v", name, toolCatalogue(r))
		}
	}
}

// A session a person approves has the prompt written for someone following
// the work and the whole catalogue of tools, offered in every request but for
// the terminal's, which come with a terminal
// (TestTheTerminalsOtherToolsComeWithATerminal); it runs the same loop
// otherwise (ADR 32, amended 2026-12-19).
func TestAnAttendedSessionHasTheInteractivePromptAndEveryTool(t *testing.T) {
	r := profileRig(t, attendedOptions, "", fake.Turn{Content: "It is a Go main package."})
	sys := r.s.loop.WindowContext().System
	if !strings.HasPrefix(sys, fullPromptStart+r.repo+".\n") || strings.Contains(sys, "You work unattended") || !strings.Contains(sys, "The user follows your work") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	for _, name := range []string{"fs-read", "fs-write", "fs-edit", "fs-list", "index-grep", "shell-exec"} {
		if !slices.Contains(toolCatalogue(r), name) {
			t.Errorf("the catalogue lacks %s: %v", name, toolCatalogue(r))
		}
	}
	if e := r.turn("what is main.go?"); e != "" {
		t.Fatal(e)
	}
	all := slices.DeleteFunc(toolCatalogue(r), func(n string) bool { return strings.HasPrefix(n, "term-") && n != "term-open" })
	if got := offeredTools(t, r, 0); !slices.Equal(got, all) {
		t.Errorf("the request offered %v, want the whole catalogue but the terminal's %v", got, all)
	}
}

// The loop's switches (docs/scheme.md §9.8) are the lean ones in every
// session; only lean-prompt, and with it the prompt and the tools, and the
// reading reminder follow whether anyone answers.
func TestTheLoopsSwitchesAreTheLeanOnesInEverySession(t *testing.T) {
	for who, adjust := range map[string]func(*Options){"unattended": unattendedOptions, "attended": attendedOptions} {
		r := profileRig(t, adjust, "")
		want := map[string]string{"lean-prompt": map[string]string{"unattended": "#t", "attended": "#f"}[who], "lean-no-read-reminder": map[string]string{"unattended": "#f", "attended": "#t"}[who], "lean-empty-reminders": "1", "lean-tools": `("shell-exec" "fs-edit" "term-open" "term-type" "term-keys" "term-screen" "term-wait" "term-close")`}
		for name, value := range want {
			if got := r.eval(name); got != value {
				t.Errorf("%s: %s = %s, want %s", who, name, got, value)
			}
		}
	}
}

// A project's init.scm loads after the default loop, so it may redefine any
// switch of it: more tools for the lean prompt, a number of reminders, or the
// lean prompt in a session a person approves.
func TestAProjectsInitCanRedefineALeanSwitch(t *testing.T) {
	r := profileRig(t, unattendedOptions, `(define lean-tools (append lean-tools '("fs-read" "index-grep")))
(define lean-empty-reminders 0)`, fake.Turn{Content: "done"})
	if e := r.turn("fix it"); e != "" {
		t.Fatal(e)
	}
	if got := offeredTools(t, r, 0); !slices.Equal(got, []string{"fs-edit", "fs-read", "index-grep", "shell-exec", "term-close", "term-keys", "term-open", "term-screen", "term-type", "term-wait"}) {
		t.Errorf("offered %v", got)
	}
	if sys := r.s.loop.WindowContext().System; !strings.Contains(sys, "; term-close hangs up on it; fs-read reads a file, or a range of its lines; index-grep searches the contents of files.") {
		t.Errorf("the lean prompt does not name the tools offered:\n%s", sys)
	}
	if len(r.srv.Requests) != 1 {
		t.Errorf("%d requests, want 1: the lean profile reminds a turn that changed nothing once, and the project said never", len(r.srv.Requests))
	}

	// In a session a person approves the same file turns the lean prompt on.
	person := profileRig(t, attendedOptions, `(define lean-prompt #t)`, fake.Turn{Content: "hello"})
	if sys := person.s.loop.WindowContext().System; !strings.HasPrefix(sys, leanPromptStart) {
		t.Fatalf("the project's lean-prompt did not win:\n%s", sys)
	}
	if e := person.turn("hi"); e != "" {
		t.Fatal(e)
	}
	if got := offeredTools(t, person, 0); !slices.Equal(got, []string{"fs-edit", "shell-exec", "term-close", "term-keys", "term-open", "term-screen", "term-type", "term-wait"}) {
		t.Errorf("offered %v", got)
	}
}

// A shell command that only reads counts as looking, for the reading nudge.
func TestShellCommandsThatOnlyLookCountAsLooking(t *testing.T) {
	const call = `(define (c line) (list (cons 'name "shell-exec") (cons 'id "x") (cons 'args (json-emit (list (cons "cmd" "bash") (cons "args" (list "-c" line)))))))`
	r := profileRig(t, unattendedOptions, "")
	if _, err := r.s.Eval(t.Context(), call); err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]bool{
		`grep -n foo a.py | head -n 20`:  true,
		`sed -n '10,40p' a.py`:           true,
		`git log --oneline -5`:           true,
		`ls django/forms; wc -l a.py`:    true,
		`cat a.py > b.py`:                false,
		`sed -i s/a/b/ a.py`:             false,
		`python -m pytest tests/ -k foo`: false,
		`python -c 'print(1)'`:           false,
		`git checkout -- a.py`:           false,
		`make test`:                      false,
	} {
		if got := r.eval(`(and (shell-look? (c "`+line+`")) #t)`) == "#t"; got != want {
			t.Errorf("%q looks = %v, want %v", line, got, want)
		}
		if got := r.eval(`(and (look-call? (c "`+line+`")) #t)`) == "#t"; got != want {
			t.Errorf("%q counts as looking = %v", line, got)
		}
	}
}

// A program of the scheme tool is no way round the guard: a write it makes
// to a path outside the repository is refused as the model's own is, and
// the file is never made; a command it runs is decided by the guard as the
// model's own call is, recorded as a guard decision. The tool is the lean
// profile's.
//
// The path is outside /tmp too: a lean session nobody approves may use /tmp as
// it uses its scratch directory (ADR 32, amended 2026-10-17), so a probe there
// would be made on purpose. /var/tmp is the system's other temporary directory,
// which that rule does not name; a machine without a usable one skips the test.
func TestTheSchemeToolDoesNotGoRoundTheGuard(t *testing.T) {
	dir, err := os.MkdirTemp("/var/tmp", "nodwyn-guard-probe-")
	if err != nil {
		t.Skipf("no /var/tmp to probe with: %v", err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if real, err := filepath.EvalSymlinks(dir); err != nil || guard.InTemp(guard.TempDir(), "", real) {
		t.Skipf("/var/tmp is inside /tmp here, which a lean session may write: %s", dir)
	}
	outside := filepath.Join(dir, "probe")
	scheme := func(id, code string) fake.Turn {
		return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "scheme", Args: map[string]any{"code": code}}}}
	}
	r := profileRigIn(t, goRepo(t), unattendedOptions, `(define lean-tools (append lean-tools '("scheme")))`,
		scheme("nested", `(shell-exec "true" '())`),
		scheme("write", `(fs-write "`+outside+`" "x")`),
		fake.Turn{Content: "I cannot write outside the repository."},
		fake.Turn{Content: "I cannot write outside the repository."},
	)
	_ = r.turn("write a file")
	if _, err := os.Stat(outside); err == nil {
		t.Fatalf("%s was made", outside)
	}
	if res := r.results()["write"]; !strings.Contains(res, "outside") {
		t.Errorf("the scheme tool's write was not refused for naming a path outside the repository: %q", res)
	}
	if !strings.Contains(r.logb.String(), `"args":"(\"true\" ())","checker":"meta","decision":"confirm","origin":"model","prim":"shell-exec"`) {
		t.Errorf("the scheme tool's command was not decided by the guard:\n%s", r.logb.String())
	}
}

// Every primitive a lean session registers is documented in docs/scheme.md as
// a full session's are (TestSessionPrimitivesAreDocumented): the scheme,
// outline and tests-for tools are the lean profile's.
func TestLeanSessionPrimitivesAreDocumented(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "scheme.md"))
	if err != nil {
		t.Fatal(err)
	}
	r := profileRig(t, unattendedOptions, "")
	for _, p := range r.s.interp.Prims() {
		if !strings.Contains(string(doc), "`("+p.Name+" ") && !strings.Contains(string(doc), "`("+p.Name+")") && !strings.Contains(string(doc), "`"+p.Name+"`") {
			t.Errorf("primitive %q is not documented in docs/scheme.md", p.Name)
		}
	}
}

// The line a lean session on commit-bench was refused (task 6e18b7ba,
// 2026-10-17), its $TMPDIR the scratch directory the core made under /tmp: a
// pattern over /tmp's scratch directories was read as naming another
// session's, though it matched its own alone. A session nobody approves runs
// it now; the shell's time limit is a second, so the sleep is not waited for.
func TestALeanSessionInTmpMayNameItsScratchDirectoryByAPattern(t *testing.T) {
	if guard.TempDir() == "" {
		t.Skip("no /tmp")
	}
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", "/tmp")
	const line = `sleep 110; ls /tmp/vd3.done 2>/dev/null || echo RUNNING; D=$(ls -td /tmp/nodwyn-scratch-*/nodwyn-validate-* 2>/dev/null | head -n1); echo "$D"`
	r := profileRigIn(t, repo, func(o *Options) { o.AutoApprove = true; o.Config.Loop.ShellTimeout = "1s" }, "",
		shellArgs("poll", "bash", "-c", line), fake.Turn{Content: "It is still running."}, fake.Turn{Content: "Nothing was to change."})
	if !strings.HasPrefix(r.s.scratch, guard.TempDir()+"/nodwyn-scratch-") {
		t.Fatalf("the scratch directory %s is not in /tmp", r.s.scratch)
	}
	if err := os.Mkdir(filepath.Join(r.s.scratch, "nodwyn-validate-1"), 0o700); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob("/tmp/nodwyn-scratch-*/nodwyn-validate-*")
	for _, m := range matches {
		if real, _ := filepath.EvalSymlinks(m); !strings.HasPrefix(real, r.s.scratch+"/") {
			t.Skipf("%s is another session's: the pattern reaches it, and is refused for that", m)
		}
	}
	if e := r.turn("validate"); e != "" {
		t.Fatal(e)
	}
	if got := resultOf(r, "poll"); got.Error != "" || !strings.Contains(got.Value, "after 1s") {
		t.Errorf("the command was not run to the time limit: %+v", got)
	}
}

// resultOf is the logged result of the call with id.
func resultOf(r *rig, id string) log.ToolResult {
	r.t.Helper()
	for _, ev := range r.logged() {
		var res log.ToolResult
		if ev.Kind == log.KindToolResult && ev.Decode(&res) == nil && res.ID == id {
			return res
		}
	}
	r.t.Fatalf("no result for call %s", id)
	return log.ToolResult{}
}

// A lean session's command still running at shell-exec's time limit is left
// running, and the session stops it, and what it started, when it closes,
// before its scratch directory, which holds the command's files, goes.
func TestALeanSessionStopsTheCommandsItLeftRunningWhenItCloses(t *testing.T) {
	r := profileRig(t, func(o *Options) { o.AutoApprove = true; o.Config.Loop.ShellTimeout = "1s" }, "",
		shellArgs("check", "bash", "-c", "sleep 60 & echo $$ $!; wait"), fake.Turn{Content: "It runs on."}, fake.Turn{Content: "Nothing to change."})
	if e := r.turn("run the check"); e != "" {
		t.Fatal(e)
	}
	got := resultOf(r, "check")
	var res struct{ Status, Stdout, Note string }
	if err := json.Unmarshal([]byte(got.Value), &res); err != nil {
		t.Fatalf("%v: %+v", err, got)
	}
	if res.Status != "still running after 1s" || !strings.Contains(res.Note, "$TMPDIR/out/1.exit") {
		t.Fatalf("%+v", res)
	}
	var shell, child int
	if _, err := fmt.Sscan(res.Stdout, &shell, &child); err != nil {
		t.Fatalf("pids %q: %v", res.Stdout, err)
	}
	if syscall.Kill(shell, 0) != nil || syscall.Kill(child, 0) != nil {
		t.Fatal("the command is not running after the turn")
	}
	if err := r.s.Close(); err != nil {
		t.Fatal(err)
	}
	if syscall.Kill(shell, 0) == nil || syscall.Kill(child, 0) == nil {
		t.Errorf("still running after the session closed: %d %d", shell, child)
	}
	if _, err := os.Stat(r.s.scratch); !os.IsNotExist(err) {
		t.Errorf("the scratch directory %s is left: %v", r.s.scratch, err)
	}
}
