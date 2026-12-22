package core

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

func TestACodeFolderIsAGitWorkTreeOrHasSources(t *testing.T) {
	for _, c := range []struct {
		files []string
		want  bool
	}{
		{nil, false},
		{[]string{"notes.txt", "report.docx", "page.html", "2026/invoices.csv"}, false},
		{[]string{"notes.txt", "a/b/tool.PY"}, true},
		{[]string{"a/b/c/tool.py"}, false},
		{[]string{"node_modules/x/index.js", ".cache/x.py"}, false},
		{[]string{"site/Makefile"}, true},
		{[]string{".git/HEAD", "notes.txt"}, true},
	} {
		root := t.TempDir()
		for _, f := range c.files {
			must.MkdirAll(t, filepath.Dir(filepath.Join(root, f)), 0o755)
			must.WriteFile(t, filepath.Join(root, f), []byte("x"), 0o644)
		}
		if got := codeFolder(root); got != c.want {
			t.Errorf("%q: %v, want %v", c.files, got, c.want)
		}
	}
}

// The rules on changing code go to a folder with code and to no other; the
// rest of how to work goes to both (ADR 32, amended 2026-12-21).
func TestOnlyACodeFolderGetsTheRulesOnCode(t *testing.T) {
	system := func(file string) string {
		repo := t.TempDir()
		must.WriteFile(t, filepath.Join(repo, file), []byte("x\n"), 0o644)
		return profileRigIn(t, repo, attendedOptions, "").s.loop.WindowContext().System
	}
	code, docs := system("main.go"), system("report.txt")
	for _, rule := range []string{"Your check loop, for a request that asks you to change code", "When an existing test fails after your change", "find the interpreter and environment it uses"} {
		if !strings.Contains(code, rule) || strings.Contains(docs, rule) {
			t.Errorf("%q: with code %v, without %v", rule, strings.Contains(code, rule), strings.Contains(docs, rule))
		}
	}
	for _, rule := range []string{"shell-exec runs one program with its arguments", "Read a long file or document", "When a run contradicts your plan, the run wins"} {
		if !strings.Contains(code, rule) || !strings.Contains(docs, rule) {
			t.Errorf("%q is missing: with code %v, without %v", rule, strings.Contains(code, rule), strings.Contains(docs, rule))
		}
	}
	for _, gone := range []string{"docs/scheme.md", "explorer", "It was written before anything ran"} {
		if strings.Contains(code, gone) {
			t.Errorf("the prompt still says %q", gone)
		}
	}
	// A folder without code is not called a repository, nor its reader a
	// coding agent; both prompts are for the person who reads the answer.
	if strings.Contains(docs, "coding agent") || strings.Contains(docs, "repository") || !strings.Contains(docs, "check the result against the files it came from") {
		t.Errorf("a folder without code gets:\n%s", docs)
	}
	if len(docs) > len(code)/2 {
		t.Errorf("a folder without code gets %d bytes of %d", len(docs), len(code))
	}
}

// A folder without code is not offered the tools that read definitions.
func TestAFolderWithoutCodeIsNotOfferedCodeTools(t *testing.T) {
	for file, want := range map[string]bool{"main.go": true, "report.txt": false} {
		repo := t.TempDir()
		must.WriteFile(t, filepath.Join(repo, file), []byte("x\n"), 0o644)
		r := profileRigIn(t, repo, attendedOptions, "", fake.Turn{Content: "hello"})
		if e := r.turn("hi"); e != "" {
			t.Fatal(e)
		}
		if got := offeredTools(t, r, 0); slices.Contains(got, "read-definition") != want || slices.Contains(got, "second-look") != want || !slices.Contains(got, "fs-read") {
			t.Errorf("with %s: offered %v", file, got)
		}
	}
}

// A session a person answers is offered term-open alone, and the terminal's
// other tools from the request after the model asks to open one (ADR 48,
// amended 2026-12-21).
func TestTheTerminalsOtherToolsComeWithATerminal(t *testing.T) {
	later := []string{"term-type", "term-keys", "term-screen", "term-wait", "term-close"}
	r := profileRig(t, attendedOptions, "",
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "o", Name: "term-open", Args: map[string]any{"cmd": "sh", "args": []string{}}}}},
		fake.Turn{Content: "open"}, fake.Turn{Content: "still open"})
	for _, text := range []string{"open a terminal", "go on"} {
		if e := r.turn(text); e != "" {
			t.Fatal(e)
		}
	}
	before, after, next := offeredTools(t, r, 0), offeredTools(t, r, 1), offeredTools(t, r, 2)
	if !slices.Contains(before, "term-open") || !slices.Contains(before, "fs-edit") {
		t.Fatalf("first offered %v", before)
	}
	for _, name := range later {
		if slices.Contains(before, name) || !slices.Contains(after, name) || !slices.Contains(next, name) {
			t.Errorf("%s: offered at first %v, after term-open %v, in the next turn %v", name, slices.Contains(before, name), slices.Contains(after, name), slices.Contains(next, name))
		}
	}
	if len(after) != len(before)+len(later) {
		t.Errorf("offered %d tools, then %d", len(before), len(after))
	}
}
