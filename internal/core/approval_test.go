package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/log"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

func toolTurn(id, name string, args map[string]any) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: name, Args: args}}}
}

func shellTurn(id, cmd string) fake.Turn {
	return toolTurn(id, "shell-exec", map[string]any{"cmd": cmd, "args": []any{}})
}

func writeTurn(id, path, content string) fake.Turn {
	return toolTurn(id, "fs-write", map[string]any{"path": path, "content": content})
}

// asked sends text, answers every confirm with answer, and returns the
// prompts the person saw.
func (r *rig) asked(text, answer string) []event.Confirm {
	r.t.Helper()
	if err := r.s.Send(text); err != nil {
		r.t.Fatal(err)
	}
	var out []event.Confirm
	for _, ev := range r.drain(answer) {
		if ev.Kind == event.PromptConfirm {
			out = append(out, ev.Payload.(event.Confirm))
		}
	}
	return out
}

// decision is the guard's last recorded decision about prim on path ("" for
// any).
func (r *rig) decision(prim, path string) log.GuardDecision {
	r.t.Helper()
	var d log.GuardDecision
	for _, ev := range r.logged() {
		var g log.GuardDecision
		if ev.Kind == log.KindGuardDecision && ev.Decode(&g) == nil && g.Prim == prim && (path == "" || g.Path == path) {
			d = g
		}
	}
	return d
}

// By default a write the pin lets through goes ahead, standing, with its
// diff in the log (ADR 35); a protected path and credential-shaped content
// still ask the person.
func TestWritesInTheFolderGoAhead(t *testing.T) {
	t.Parallel()
	r := newRig(t, false,
		writeTurn("1", "notes/plan.md", "first step\n"),
		writeTurn("2", "Makefile", "all:\n"),
		writeTurn("3", "keys.txt", "sk-ant-abcdefgh1234"),
		fake.Turn{Content: "done"})
	asked := r.asked("write the plan", "n")
	if b, err := os.ReadFile(filepath.Join(r.repo, "notes", "plan.md")); err != nil || string(b) != "first step\n" {
		t.Fatalf("the write did not go ahead: %q %v", b, err)
	}
	d := r.decision("fs-write", "notes/plan.md")
	if d.Decision != "allow" || d.Checker != "standing" || !strings.Contains(d.Reason, "approval.writes") || !strings.Contains(d.Detail, "+first step") {
		t.Fatalf("the write's decision: %+v", d)
	}
	if len(asked) != 2 || asked[0].Prompt.Path != "Makefile" || !asked[0].Prompt.Security || !asked[1].Prompt.Security {
		t.Fatalf("want the protected path and the credential asked, got %+v", asked)
	}
	for _, f := range []string{"Makefile", "keys.txt"} {
		if _, err := os.Stat(filepath.Join(r.repo, f)); !os.IsNotExist(err) {
			t.Fatalf("%s was written after a no", f)
		}
	}
}

// A command is the person's to answer: the judge answers no confirm since
// it left the loop (ADR 46, amended 2026-12-19), even where one is set up.
func TestCommandsAskThePerson(t *testing.T) {
	t.Parallel()
	r := newRig(t, false, shellTurn("1", "true"), fake.Turn{Content: "done"})
	asked := r.asked("run it", "y")
	if len(asked) != 1 || asked[0].Prompt.Prim != "shell-exec" {
		t.Fatalf("want one command prompt, got %+v", asked)
	}
	if d := r.decision("shell-exec", ""); d.Answer != "yes" || d.Actor == "judge" {
		t.Fatalf("decision: %+v", d)
	}
}
