package core

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	_ "github.com/fclaude/nodwyn/internal/frontend/termvt" // the emulator a binary links in
	"github.com/fclaude/nodwyn/internal/log"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// Every session has the terminal (ADR 48, amended 2026-12-19): its tools are
// registered and offered with no setting, and nothing says it is
// experimental any more.
func TestTerminalToolsAreOnByDefault(t *testing.T) {
	t.Parallel()
	r := newRig(t, true)
	for _, name := range []string{"term-open", "term-type", "term-keys", "term-screen", "term-wait", "term-close"} {
		p, ok := r.s.interp.Lookup(name)
		if !ok || !p.Tool() {
			t.Errorf("%s is not a tool of a default session", name)
		}
		if ok && strings.Contains(strings.ToLower(p.Meta.Doc), "experimental") {
			t.Errorf("%s still says it is experimental", name)
		}
	}
	if strings.Contains(r.logb.String(), "Experimental") {
		t.Error("a session says the terminal is experimental")
	}
}

// Opening a terminal with the box off asks once; after that the
// model types and presses keys without being asked, and ending the session
// hangs up on a terminal the model left open.
func TestTerminalAsksOnceAndEndsWithTheSession(t *testing.T) {
	t.Parallel()
	r := newRigCalls(t, false, 20, nil,
		toolTurn("1", "term-open", map[string]any{"cmd": "sh", "args": []any{"-c", "echo $$ > term.pid; exec cat"}, "cols": 60, "rows": 12}),
		toolTurn("2", "term-type", map[string]any{"id": "t1", "text": "basil\n"}),
		toolTurn("3", "term-keys", map[string]any{"id": "t1", "keys": []any{"x", "Enter"}}),
		toolTurn("4", "term-screen", map[string]any{"id": "t1"}),
		fake.Turn{Content: "done"})
	asked := r.asked("open a terminal", "y")
	if len(asked) != 1 || asked[0].Prompt.Prim != "term-open" || !strings.Contains(strings.Join(asked[0].Prompt.Reasons, " "), "what it types there is not checked") {
		t.Fatalf("want one prompt, for term-open, saying what it types is not checked: %+v", asked)
	}
	results := map[string]string{}
	for _, ev := range r.logged() {
		var tr log.ToolResult
		if ev.Kind == log.KindToolResult && ev.Decode(&tr) == nil {
			if !tr.OK {
				t.Errorf("%s failed: %s", tr.Name, tr.Error)
			}
			results[tr.Name] = tr.Value
		}
	}
	if !strings.Contains(results["term-open"], " 60x12") || strings.Count(results["term-type"], "basil") != 2 || strings.Count(results["term-screen"], "| x") != 2 {
		t.Fatalf("results: %q", results)
	}
	raw, err := os.ReadFile(filepath.Join(r.repo, "term.pid"))
	if err != nil {
		t.Fatalf("the program did not run in the repository: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, 0); err != nil {
		t.Fatalf("the terminal's program is not running: %v", err)
	}
	r.s.Close()
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the terminal's program still runs after the session closed")
		}
	}
}
