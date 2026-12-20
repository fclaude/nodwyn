package core

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/sandbox"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// Boxed MCP servers (ADR 23, amended 2026-12-19): a server that names a
// program runs in a work box of its own. These tests run the probe server
// (test/fakes/mcp/stdio) for real and are skipped where no box can run.

// buildHost builds pkg, from the repository's root, for this computer.
func buildHost(t *testing.T, pkg, out string) {
	t.Helper()
	gocmd, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command to build ", pkg, " with")
	}
	_, file, _, _ := runtime.Caller(0)
	cmd := exec.Command(gocmd, "build", "-o", out, pkg)
	cmd.Dir = filepath.Join(filepath.Dir(file), "..", "..")
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, b)
	}
}

// boxedWorld is a workspace whose bin/ holds the probe server, a docs/
// folder the server may read, a file it may not, and a file outside every
// box.
type boxedWorld struct {
	repo, outside string
	paths         config.Paths
}

func newBoxedWorld(t *testing.T) *boxedWorld {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	w := &boxedWorld{repo: filepath.Join(root, "work"), paths: config.PathsUnder(filepath.Join(root, "config"), filepath.Join(root, "data"))}
	must.MkdirAll(t, filepath.Join(w.repo, "bin"), 0o755)
	must.MkdirAll(t, filepath.Join(w.repo, "docs"), 0o755)
	must.MkdirAll(t, w.paths.ConfigDir, 0o700)
	must.WriteFile(t, filepath.Join(w.repo, "docs", "note.txt"), []byte("in the mount"), 0o644)
	must.WriteFile(t, filepath.Join(w.repo, "secret.txt"), []byte("WORKSPACE-SECRET"), 0o644)
	// /var/tmp is out of every box's reach on both systems; the test's
	// temporary directory can be under /tmp (make test's RAM workspace).
	dir, err := os.MkdirTemp("/var/tmp", "nodwyn-boxed-mcp-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	w.outside = filepath.Join(dir, "outside.txt")
	must.WriteFile(t, w.outside, []byte("OUTSIDE-SECRET"), 0o600)
	buildHost(t, "./test/fakes/mcp/stdio", filepath.Join(w.repo, "bin", "probe"))
	t.Setenv("NODWYN_HOST_CANARY", "host-environment")
	return w
}

func (w *boxedWorld) server() config.MCPServer {
	tools := map[string]config.MCPTool{"write": {On: true}}
	for _, name := range []string{"read", "fetch", "dial", "env"} {
		tools[name] = config.MCPTool{Effect: config.EffectRead, On: true}
	}
	return config.MCPServer{Name: "probe", Transport: config.TransportBox, Command: filepath.Join(w.repo, "bin", "probe"),
		Network: []string{"example.com"}, Mounts: []string{"bin", "docs"}, Workspaces: []string{w.repo}, Tools: tools}
}

func (w *boxedWorld) options(cfg config.Config) Options {
	return Options{Config: cfg, Repo: w.repo, Paths: w.paths, Version: "test"}
}

// A boxed server starts, is reviewed and answers its tools' calls, whose
// results are external:mcp; it reads the folders its entry lists and
// nothing else of the workspace or the computer, writes none of them
// read-only, gets nothing of nodwyn's environment, and reaches no host but
// its own: not the task's, by its proxy or around it. And its host is not
// the task's: a command that connects to it is asked about.
func TestABoxedServerIsKeptToItsBox(t *testing.T) {
	t.Setenv(config.BoxEnv, config.BoxOn)
	w := newBoxedWorld(t)
	cfg := config.Default()
	cfg.Box.Hosts = []string{"example.org"} // the task's, not the server's
	server := w.server()
	tools, manifest, err := InspectMCP(w.options(cfg), server)
	if errors.Is(err, sandbox.ErrUnavailable) {
		t.Skipf("no work box here: %v", err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 6 {
		t.Fatalf("inspection: %d tools", len(tools))
	}
	server.Manifest = manifest
	if err := config.SaveMCPServer(config.MCPFile(w.paths), server); err != nil {
		t.Fatal(err)
	}
	call := func(id, tool string, args map[string]any) fake.ToolCall {
		return fake.ToolCall{ID: id, Name: "probe__" + tool, Args: args}
	}
	srv := fake.NewT(t,
		fake.Turn{ToolCalls: []fake.ToolCall{
			call("mount", "read", map[string]any{"path": filepath.Join(w.repo, "docs", "note.txt")}),
			call("work", "read", map[string]any{"path": filepath.Join(w.repo, "secret.txt")}),
			call("out", "read", map[string]any{"path": w.outside}),
			call("ro", "write", map[string]any{"path": filepath.Join(w.repo, "docs", "planted.txt"), "text": "x"}),
			call("task", "fetch", map[string]any{"url": "http://example.org/"}),
			call("other", "fetch", map[string]any{"url": "http://example.invalid/"}),
			call("direct", "dial", map[string]any{"address": "1.1.1.1:443"}),
			call("env", "env", map[string]any{"name": "NODWYN_HOST_CANARY"}),
		}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "curl", Name: "shell-exec", Args: map[string]any{"cmd": "curl", "args": []any{"-s", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", "20", "http://example.com/"}}}}},
		fake.Turn{Content: "probed"},
	)
	t.Cleanup(srv.Close)
	cfg.Control.URL, cfg.Control.Model = srv.URL, "test-model"
	o := w.options(cfg)
	o.Provider = llm.NewOllama(srv.URL)
	logb := &logbuf.Buffer{}
	o.LogWriter = logb
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	status := s.MCP()
	if len(status) != 1 || status[0].State != "ready" || status[0].Transport != "box" || status[0].Host != "mcp:probe" || len(status[0].Tools) != 5 {
		t.Fatalf("status: %+v", status)
	}
	r := &rig{t: t, s: s, srv: srv, repo: w.repo, logb: logb}
	if got := r.eval(`(taint-of (probe__env "HOME"))`); got != `("external:mcp")` {
		t.Fatalf("a boxed server's result is tainted %s", got)
	}
	s.Send("probe the box")
	var asked []event.Confirm
	for _, e := range r.drain("y") {
		if e.Kind == event.PromptConfirm {
			asked = append(asked, e.Payload.(event.Confirm))
		}
	}
	var prims []string
	for _, c := range asked {
		prims = append(prims, c.Prompt.Prim+" "+c.Prompt.Args)
		if c.Prompt.Prim == "probe__write" && !slices.ContainsFunc(c.Prompt.Reasons, func(r string) bool { return strings.Contains(r, "the boxed server probe (network: example.com)") }) {
			t.Errorf("the undeclared tool's confirm does not name the boxed server: %q", c.Prompt.Reasons)
		}
	}
	if len(asked) != 2 || asked[0].Prompt.Prim != "probe__write" || prims[1] != "network example.com" {
		t.Fatalf("asked %q: the undeclared tool, then the task's connection to the server's host", prims)
	}
	logText := logb.String()
	for _, want := range []string{
		"read: in the mount",
		`"allowed":false,"host":"example.org","method":"GET","port":80,"reason":"not on the server's network list","server":"probe"`,
		`"allowed":false,"host":"example.invalid","method":"GET","port":80,"reason":"not on the server's network list","server":"probe"`,
		"status 403",
		`"value":"unset"`,
	} {
		if !strings.Contains(logText, want) {
			t.Errorf("the log lacks %q", want)
		}
	}
	for _, leak := range []string{"WORKSPACE-SECRET", "OUTSIDE-SECRET", `"value":"connected"`, `"value":"written"`} {
		if strings.Contains(logText, leak) {
			t.Errorf("the box let through %q:\n%s", leak, logText)
		}
	}
	if _, err := os.Stat(filepath.Join(w.repo, "docs", "planted.txt")); err == nil {
		t.Error("the server wrote a read-only mount")
	}
	if !strings.Contains(logText, `"mcp.egress"`) || !strings.Contains(logText, `"server":"probe"`) {
		t.Errorf("the server's proxy reports were not recorded as mcp.egress:\n%s", logText)
	}
	cache := mcpBoxCache(s.project(), "probe")
	s.Close()
	if left, _ := filepath.Glob(filepath.Join(cache, "nodwyn-scratch-*")); len(left) != 0 {
		t.Errorf("the server's temporary directory outlived the session: %v", left)
	}
}

// Where no box can run, a boxed server is not started, and says why, in a
// task and in Connections: nothing runs it without a box.
func TestABoxedServerWithoutABoxIsNotStarted(t *testing.T) {
	open := openServerBox
	openServerBox = func(sandbox.Policy) (*sandbox.Box, error) {
		return nil, fmt.Errorf("%w: sandbox-exec cannot apply a profile here", sandbox.ErrUnavailable)
	}
	t.Cleanup(func() { openServerBox = open })
	root := t.TempDir()
	repo := filepath.Join(root, "work")
	must.MkdirAll(t, repo, 0o755)
	marker := filepath.Join(root, "ran")
	paths := config.PathsUnder(filepath.Join(root, "config"), filepath.Join(root, "data"))
	must.MkdirAll(t, paths.ConfigDir, 0o700)
	server := config.MCPServer{Name: "probe", Transport: config.TransportBox, Command: "/bin/sh", Args: []string{"-c", "touch " + marker},
		Manifest: "approved", Workspaces: []string{repo}, Tools: map[string]config.MCPTool{}}
	if err := config.SaveMCPServer(config.MCPFile(paths), server); err != nil {
		t.Fatal(err)
	}
	o := Options{Config: config.Default(), Repo: repo, Paths: paths, Version: "test", LogWriter: &logbuf.Buffer{}}
	if _, _, err := InspectMCP(o, server); err == nil || !strings.Contains(err.Error(), "none can run here") {
		t.Fatalf("inspection: %v", err)
	}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	status := s.MCP()
	if len(status) != 1 || status[0].State != "unavailable" || !strings.Contains(status[0].Detail, "a boxed server runs only in a work box") || len(status[0].Tools) != 0 {
		t.Fatalf("status: %+v", status)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the server ran without a box")
	}
}
