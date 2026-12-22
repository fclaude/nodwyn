package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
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

// A question to the judge has the .env's secrets cut from it too, in its text
// and in its instructions: a Scheme program can send a command's output there
// before any record of it is made (ADR 19). The setting beside the secret goes.
func TestTheJudgeIsNotSentADotEnvsSecrets(t *testing.T) {
	const secret = "plain-db-password-42"
	judge := newFakeJudge(t, noul(0.5))
	r := judgedRigWith(t, judge, config.JudgeContentFull, "", func(o *Options) {
		must.WriteFile(t, filepath.Join(o.Repo, ".env"), []byte("NODE_ENV=development\nDB_PASSWORD="+secret+"\n"), 0o600)
	})
	r.eval(`(judge-yes-no "NODE_ENV=development\nDB_PASSWORD=` + secret + `" "is ` + secret + ` a good password?")`)
	if len(judge.bodies) != 1 {
		t.Fatalf("%d questions reached the judge", len(judge.bodies))
	}
	if sent := judge.bodies[0]; strings.Contains(sent, secret) || strings.Count(sent, "[REDACTED file-secret]") != 2 || !strings.Contains(sent, "NODE_ENV=development") {
		t.Fatalf("the judge was sent %s", sent)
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
