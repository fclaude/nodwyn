package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// The lean prompt says who and where, the tools in one phrase each, where
// throwaway files go, one sentence on the work and one on the answer, and
// nothing else: none of the behavioural sentences had earned its place in the
// measurements (ADR 32, amended 2026-10-17).
func TestTheLeanPromptIsShortAndGeneric(t *testing.T) {
	r := profileRig(t, unattendedOptions, "", fake.Turn{Content: "done"})
	want := "You are a coding agent working in the repository at " + r.repo + ", unattended: nobody approves or answers your calls.\n" +
		"Your tools: shell-exec runs a program (cmd and args, no shell; use bash with args [\"-c\", \"...\"] for pipes, redirects or several commands); fs-edit replaces exact text in a file; term-open runs a program in a real terminal (a shell, tmux, an editor, a REPL) and shows its screen; term-type types text into it; term-keys presses keys in it (Enter, Escape, C-c, arrows); term-screen shows its screen; term-wait waits for text on it or for it to go quiet; term-close hangs up on it. Paths are relative to the repository root; throwaway files go in $TMPDIR or /tmp.\n" +
		"Do what the request asks, then check it by running something that exercises the change.\n" +
		"When you are done, say what you changed, what you ran and what it showed, and anything you could not check.\n"
	if got := r.s.loop.WindowContext().System; got != want {
		t.Fatalf("the lean prompt:\n%s\nwant:\n%s", got, want)
	}
}

// A repository's AGENTS.md is its maintainers' word, not the harness's, so the
// lean prompt carries it as the full ones do (ADR 36; ADR 32, amended
// 2026-10-18): after the last fixed sentence, which stays the cached prefix
// byte for byte, under the same heading, capped and redacted as there, and
// left out where a project redefines (project-instructions-section). The
// agent's own notes from earlier sessions stay out of the lean prompt.
func TestTheLeanPromptCarriesTheRepositorysAgentsFile(t *testing.T) {
	repo := t.TempDir()
	if err := os.WriteFile(filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	adjust := unattendedOptions
	system := func(init string) string {
		t.Helper()
		r := profileRigIn(t, repo, adjust, init, fake.Turn{Content: "done"})
		return r.s.loop.WindowContext().System
	}
	writeAgents := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const heading = "\nInstructions from the repository's AGENTS.md, written by its maintainers for coding agents. Follow them where they apply; where the request says otherwise, follow the request.\n"
	fixed := system("")
	if !strings.HasPrefix(fixed, leanPromptStart) || strings.Contains(fixed, "AGENTS.md") {
		t.Fatalf("without AGENTS.md:\n%s", fixed)
	}

	const canary = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"
	writeAgents("# Working here\n\n- Validate with make accept.\n- key: " + canary + "\n")
	got := system("")
	if !strings.HasPrefix(got, fixed+heading+"# Working here\n\n- Validate with make accept.\n- key: ") || strings.Count(got, "Instructions from the repository's AGENTS.md") != 1 {
		t.Fatalf("a lean session in a repository with AGENTS.md:\n%s", got)
	}
	if strings.Contains(got, canary) {
		t.Fatalf("a credential in AGENTS.md reached the lean prompt:\n%s", got)
	}

	writeAgents(strings.Repeat("- a rule that goes on\n", 2000))
	if long := system(""); !strings.HasPrefix(long, fixed+heading+"- a rule that goes on\n") ||
		!strings.HasSuffix(long, "\n[AGENTS.md is longer: read the rest with fs-read]") || len(long)-len(fixed) > 32<<10+300 {
		t.Fatalf("a long AGENTS.md added %d bytes to the lean prompt", len(long)-len(fixed))
	}

	// The agent's notes stay out, though the same init gives them to a
	// session a person answers, whose prompt is the interactive one.
	writeAgents("- Validate with make accept.\n")
	notes := `(define (project-notes) "- tests: make check")`
	if lean := system(notes); lean != fixed+heading+"- Validate with make accept." {
		t.Fatalf("with notes, the lean prompt:\n%s", lean)
	}
	adjust = attendedOptions
	if full := system(notes); !strings.Contains(full, "\n\nInstructions from the repository's AGENTS.md") || !strings.HasSuffix(full, "Notes kept from earlier sessions in this repository, written by the agent: useful leads, but check them before relying on them.\n- tests: make check") {
		t.Fatalf("the interactive prompt with AGENTS.md and notes:\n%s", full)
	}
	adjust = unattendedOptions

	// A project that wants it out redefines the section, and the lean prompt is
	// the fixed one again; so it is when the file goes.
	if out := system(`(define (project-instructions-section) "")`); out != fixed {
		t.Fatalf("with the section redefined to nothing:\n%s", out)
	}
	if err := os.RemoveAll(filepath.Join(repo, ".nodwyn")); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(repo, "AGENTS.md"))
	if again := system(""); again != fixed {
		t.Fatalf("AGENTS.md removed:\n%s", again)
	}
}

// A lean run's requests carry no plan: no header, no plan-step, no plan-write,
// though the one-line plan is recorded for the core and the person, hidden.
// With lean-plan-hidden off (as full.scm has it) the same run shows it, as it
// did (ADR 32, amended 2026-10-17).
func TestALeanRunShowsTheModelNoPlan(t *testing.T) {
	for _, init := range []string{"", "(define lean-plan-hidden #f)"} {
		turns := []fake.Turn{shell("look", "ls"), {Content: "done"}, {Content: "done"}, {Content: "done"}}
		r := profileRig(t, func(o *Options) { o.AutoApprove = true; o.Unattended = true }, init, turns...)
		if err := r.s.SendRunTurn("change main.go", "TASK COMPLETE", 1, 1); err != nil {
			t.Fatal(err)
		}
		_ = r.failure()
		if len(r.srv.Requests) == 0 {
			t.Fatalf("%q: no request", init)
		}
		if !strings.Contains(r.logb.String(), `"kind":"gate.plan"`) {
			t.Errorf("%q: no plan was recorded", init)
		}
		if init != "" {
			if raw := string(r.srv.Requests[0].Raw); !strings.Contains(raw, "Plan for the current task") || !strings.Contains(raw, "plan's next unmarked step") {
				t.Errorf("with lean-plan-hidden off the run's first request shows no plan")
			}
			continue
		}
		for i := range r.srv.Requests {
			raw := string(r.srv.Requests[i].Raw)
			for _, word := range []string{"Plan for the current task", "plan-step", "plan-write", "plan's next unmarked step"} {
				if strings.Contains(raw, word) {
					t.Errorf("lean request %d carries %q", i, word)
				}
			}
		}
		if !strings.Contains(r.logb.String(), `"hidden":true`) {
			t.Errorf("the one-line plan was not recorded hidden")
		}
	}
}

// The lean harness says little (ADR 32, amended 2026-10-17). Where nobody
// answers, twelve rounds in a row that only read get the reading reminder
// (amended 2026-12-21), which names no tool the lean prompt leaves out, and a
// turn that changed nothing is told so once, generically. A project can turn
// the reading reminder off.
func TestTheLeanHarnessSaysLittle(t *testing.T) {
	const off = "(define lean-no-read-reminder #t)"
	for _, c := range []struct {
		name, init string
		adjust     func(*Options)
		reminded   bool
	}{{"unattended", "", unattendedOptions, true}, {"unattended, off", off, unattendedOptions, false}} {
		var turns []fake.Turn
		for i := 0; i < 12; i++ {
			turns = append(turns, shell(fmt.Sprint("r", i), fmt.Sprintf("sed -n '%d,%dp' main.go", i+1, i+2)))
		}
		for i := 0; i < 6; i++ {
			turns = append(turns, fake.Turn{Content: "done"})
		}
		r := profileRig(t, c.adjust, c.init, turns...)
		if e := r.turn("fix it"); e != "" {
			t.Fatalf("%s: %s", c.name, e)
		}
		var all []string
		for i := range r.srv.Requests {
			all = append(all, lastMessage(r, i))
		}
		said := strings.Join(all, "\n---\n")
		if n := strings.Count(said, "You have only read"); (n == 1) != c.reminded || n > 1 {
			t.Errorf("%s: %d reading reminders", c.name, n)
		}
		if strings.Contains(said, "plan-write") {
			t.Errorf("%s: told to use plan-write:\n%s", c.name, said)
		}
		const generic = "No file has changed. If the request needs a change, make it; if it does not, say what you ran that shows the code already does what is asked."
		if strings.Count(said, generic) != 1 {
			t.Errorf("%s: the no-change reminder %d times in\n%s", c.name, strings.Count(said, generic), said)
		}
	}
}

// A session a person answers gets no reading reminder: only sessions nobody
// answers were measured with it (ADR 32, amended 2026-12-21).
func TestAnAttendedSessionGetsNoReadingReminder(t *testing.T) {
	var turns []fake.Turn
	for i := 0; i < 14; i++ {
		turns = append(turns, look(fmt.Sprint("r", i), "index-grep", map[string]any{"path": ".", "pattern": fmt.Sprint("word", i)}))
	}
	r := profileRig(t, attendedOptions, "", append(turns, fake.Turn{Content: "done"})...)
	if e := r.turn("what does main.go do?"); e != "" {
		t.Fatal(e)
	}
	if len(r.srv.Requests) != 15 {
		t.Fatalf("%d requests, want 15", len(r.srv.Requests))
	}
	if n := requestsMention(r, "You have only read"); n != 0 {
		t.Errorf("%d requests carry the reading reminder", n)
	}
}
