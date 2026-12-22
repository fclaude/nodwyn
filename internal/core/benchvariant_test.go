package core

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// The benchmark's variant attended.scm gives a session nobody answers the
// system prompt of one a person answers, to the byte, and its tools, in
// a folder with code and in one without, and the terminal's other
// tools once a terminal was asked for: a change to either in the default
// loop that the variant does not follow would have it measure something else
// (ADR 69, amended 2026-12-21).
func TestTheBenchmarksAttendedVariantIsAnAttendedSession(t *testing.T) {
	variant, err := os.ReadFile(filepath.Join("..", "..", "test", "bench", "variants", "attended.scm"))
	if err != nil {
		t.Fatal(err)
	}
	titled := func(adjust func(*Options)) func(*Options) {
		return func(o *Options) { adjust(o); o.Titles = true }
	}
	for _, file := range []string{"main.go", "report.txt"} {
		repo := t.TempDir()
		must.WriteFile(t, filepath.Join(repo, file), []byte("x\n"), 0o644)
		open := fake.Turn{ToolCalls: []fake.ToolCall{{ID: "o", Name: "term-open", Args: map[string]any{"cmd": "sh", "args": []string{}}}}}
		attended := profileRigIn(t, repo, titled(attendedOptions), "", open, fake.Turn{Content: "open"})
		// The variant's session is told once that nothing changed.
		run := profileRigIn(t, repo, titled(func(o *Options) { o.AutoApprove, o.Unattended = true, true }), string(variant),
			open, fake.Turn{Content: "open"}, fake.Turn{Content: "open"})
		if got, want := run.s.loop.WindowContext().System, attended.s.loop.WindowContext().System; got != want {
			t.Errorf("%s: the variant's prompt:\n%s\nan attended session's:\n%s", file, got, want)
		}
		// What a command's text says and whether reading is cut short follow
		// these two, which no request of this short a turn shows.
		const switches = "(list lean-prompt lean-no-read-reminder)"
		if got, want := run.eval(switches), attended.eval(switches); got != want {
			t.Errorf("%s: %s is %s in the variant, %s in an attended session", file, switches, got, want)
		}
		for _, r := range []*rig{attended, run} {
			if e := r.turn("open a terminal"); e != "" {
				t.Fatal(e)
			}
		}
		for i, when := range []string{"at first", "after term-open"} {
			got, want := offeredTools(t, run, i), offeredTools(t, attended, i)
			if !slices.Equal(got, want) {
				t.Errorf("%s: %s the variant offered %v, an attended session %v", file, when, got, want)
			}
		}
	}
}
