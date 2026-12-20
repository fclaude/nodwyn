package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// A .env written after the session started is read again as the next turn
// starts, so a command in the box that prints it in that turn has its secret cut from
// the log and from what the model is sent; the setting beside it, which no
// name or length marks as secret, is not (ADR 65, amended 2026-12-19).
func TestADotEnvWrittenMidSessionIsRedactedFromCommands(t *testing.T) {
	const secret = "plain-db-password-42"
	r := boxedRig(t, nil,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "c", Name: "shell-exec", Args: map[string]any{"cmd": "cat", "args": []any{".env"}}}}},
		fake.Turn{Content: "done"})
	must.WriteFile(t, filepath.Join(r.repo, ".env"), []byte("NODE_ENV=development\nDB_PASSWORD="+secret+"\n"), 0o600)
	if e := r.turn("show me the settings"); e != "" {
		t.Fatal(e)
	}
	if log := r.logb.String(); strings.Contains(log, secret) || !strings.Contains(log, "[REDACTED file-secret]") || !strings.Contains(log, "NODE_ENV=development") {
		t.Fatalf("the .env's secret was not cut, or its setting was:\n%s", log)
	}
	for i, req := range r.srv.Requests {
		if strings.Contains(string(req.Raw), secret) {
			t.Fatalf("request %d to the model holds the secret", i)
		}
	}
}

// In the box, the file tools read what the box reads outside the workspace,
// its seeds (a module's source under ~/go/pkg/mod), and do not write there:
// the box only reads them too (ADR 65, amended 2026-12-19).
func TestABoxedSessionsFileToolsReadTheBoxsSeeds(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(home, "go", "pkg", "mod", "example.com", "m@v1.0.0", "m.go")
	must.MkdirAll(t, filepath.Dir(src), 0o755)
	must.WriteFile(t, src, []byte("package m // seeded module source\n"), 0o644)
	r := boxedRig(t, nil,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "r", Name: "fs-read", Args: map[string]any{"path": src}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "w", Name: "fs-write", Args: map[string]any{"path": src, "content": "package m // changed\n"}}}},
		fake.Turn{Content: "done"})
	if e := r.turn("read the module"); e != "" {
		t.Fatal(e)
	}
	log := r.logb.String()
	if !strings.Contains(log, "seeded module source") {
		t.Fatalf("fs-read did not read the box's seed:\n%s", log)
	}
	if got, _ := os.ReadFile(src); string(got) != "package m // seeded module source\n" {
		t.Fatalf("fs-write changed a seed the box only reads: %q", got)
	}
}
