package plain

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// The question lists the answers the guard offers, each independently, as
// the console does: a prompt with a binding proposal offers the binding, and a
// command or a write no standing answer (ADR 65, amended 2026-12-10; ADR 17,
// amended 2026-12-19).
func TestApprovalQuestionListsWhatTheGuardOffers(t *testing.T) {
	row := binding.Binding{Class: "service", Dest: "api.test", Methods: []string{"POST"}, Positions: []string{"body"}}
	for _, c := range []struct {
		name   string
		prompt guard.Prompt
		want   string
	}{
		{"plain", guard.Prompt{Prim: "http-request"}, "allow? [y/N] "},
		{"security", guard.Prompt{Prim: "fs-write", Path: "notes/a", Security: true}, "allow? [y/N] "},
		{"protected", guard.Prompt{Prim: "fs-write", Path: ".nodwyn/allow.toml"}, "allow? [y/N] "},
		{"write", guard.Prompt{Prim: "fs-write", Path: "notes/a"}, "allow? [y/N] "},
		{"command", guard.Prompt{Prim: "shell", Argv: []string{"go", "test"}}, "allow? [y/N] "},
		{"command with a binding", guard.Prompt{Prim: "shell", Argv: []string{"go", "test"}, Binding: &row}, "allow? [y/N/b=bind this exact scope persistently and allow] "},
		// A yes to a new host is kept for the project, and is not said to be
		// an answer to one call.
		{"new host", guard.Prompt{Prim: "network", Args: "api.test", Security: true}, "allow for this project? [y/N] "},
	} {
		if got := approvalQuestion(c.prompt); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The heading names the host a command reached for, not the primitive that
// asks, and any other call as it is written.
func TestConfirmHeadingNamesTheHost(t *testing.T) {
	for _, c := range []struct {
		prompt guard.Prompt
		want   string
	}{
		{guard.Prompt{Prim: "network", Args: "api.test:8443"}, "connect to api.test:8443?"},
		{guard.Prompt{Prim: "fs-write", Args: `("notes/a" "x")`}, `confirm: fs-write ("notes/a" "x")`},
	} {
		if got := confirmHeading(c.prompt); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
		}
	}
}

// "a", which once approved a write's folder for the session, is an answer
// no prompt offers now: it declines, and the write is not made.
func TestLineModeAlwaysDeclinesAWrite(t *testing.T) {
	srv := fake.NewT(t,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "w", Name: "fs-write", Args: map[string]any{"path": "notes/a.txt", "content": "a"}}}},
		fake.Turn{Content: "done"})
	o := testOptions(t, srv.URL)
	o.Config.Approval.Writes = "ask"
	must.MkdirAll(t, filepath.Join(o.Repo, "notes"), 0o755)
	client, _ := testDaemon(t, o)
	id := openTask(t, client, o.Repo)
	out := runChat(t, &Chat{Client: client, ID: id, In: strings.NewReader("write a note\na\n")})
	if !strings.Contains(out, "allow? [y/N] ") {
		t.Fatalf("the question offered more than y and n:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(o.Repo, "notes", "a.txt")); !os.IsNotExist(err) {
		t.Fatalf("the write was made after \"a\": %v\n%s", err, out)
	}
}
