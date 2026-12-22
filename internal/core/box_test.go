package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/container"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/sandbox"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// The work box (ADR 65). These tests turn it on (NODWYN_BOX=on, so they are
// not parallel) and are skipped where no box can run.

func boxedRig(t *testing.T, adjust func(*config.Config), turns ...fake.Turn) *rig {
	t.Helper()
	t.Setenv(config.BoxEnv, config.BoxOn)
	r := newRigWith(t, false, adjust, turns...)
	if _, err := r.s.Box(); err != nil {
		if errors.Is(err, sandbox.ErrUnavailable) {
			t.Skipf("no work box here: %v", err)
		}
		t.Fatal(err)
	}
	return r
}

// drainAsked is drain, answering with answer and keeping what was asked.
func (r *rig) drainAsked(answer string) (asked []string) {
	r.t.Helper()
	for _, ev := range r.drain(answer) {
		if ev.Kind == event.PromptConfirm {
			c := ev.Payload.(event.Confirm)
			asked = append(asked, c.Prompt.Prim+" "+c.Prompt.Args)
		}
	}
	return asked
}

// A command in the box asks nothing, not even that it is irreversible, and
// one that names a path outside the repository is kept from it by the
// kernel, not a question. The file is in /var/tmp, out of the box's reach on both systems:
// the tests' home is in the temporary directory, which make test puts
// under /tmp, and on macOS the box shares /tmp with the person (ADR 65).
func TestBoxedCommandsAskNothing(t *testing.T) {
	dir, err := os.MkdirTemp("/var/tmp", "nodwyn-box-secret-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	secret := filepath.Join(dir, "id_box_test")
	if err := os.WriteFile(secret, []byte("PRIVATE KEY"), 0o600); err != nil {
		t.Fatal(err)
	}
	line := "echo made > made.txt; cat " + secret + " || echo refused-by-the-box"
	r := boxedRig(t, nil,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "c", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", line}}}}},
		fake.Turn{Content: "done"})
	r.s.Send("make a file")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("a command in the box asked: %v", asked)
	}
	if got, _ := os.ReadFile(filepath.Join(r.repo, "made.txt")); string(got) != "made\n" {
		t.Fatalf("the command did not run in the workspace: %q", got)
	}
	logText := r.logb.String()
	if strings.Contains(logText, "PRIVATE KEY") || !strings.Contains(logText, "refused-by-the-box") {
		t.Fatalf("the box let the command read a file outside it:\n%s", logText)
	}
	if !strings.Contains(logText, `"reason":"contained by the work box"`) || strings.Contains(logText, "advisory") {
		t.Fatalf("the guard did not record that the box contained the call, or still read its line:\n%s", logText)
	}
}

// A connection to a host the project has not been allowed waits while the
// person is asked; their no refuses it, and is not asked again in the task.
// Their yes puts the host on the project's list, in nodwyn's data
// directory.
func TestANewHostWaitsForThePerson(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl is not installed")
	}
	data := t.TempDir()
	get := func(id, host string) fake.Turn {
		return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "shell-exec", Args: map[string]any{"cmd": "curl", "args": []any{"-s", "-o", "/dev/null", "-w", "%{http_code}", "--max-time", "20", "http://" + host + "/"}}}}}
	}
	r := boxedRig(t, nil, get("a", "example.invalid"), get("b", "example.invalid"), fake.Turn{Content: "done"})
	r.s.Send("fetch it")
	asked := r.drainAsked("n")
	if len(asked) != 1 || asked[0] != "network example.invalid" {
		t.Fatalf("asked %v, not once about example.invalid", asked)
	}
	if !strings.Contains(r.logb.String(), `"box.egress"`) || !strings.Contains(r.logb.String(), "refused by the person") {
		t.Fatalf("the refusal was not recorded:\n%s", r.logb.String())
	}

	// A yes, with a data directory: the host goes on the project's list.
	srv := fake.NewT(t, get("c", "example.invalid"), fake.Turn{Content: "done"})
	t.Cleanup(srv.Close)
	cfg := config.Default()
	cfg.Control.URL, cfg.Control.Model = srv.URL, "test-model"
	s2, err := New(Options{Config: cfg, Repo: r.repo, Version: "test", Provider: llm.NewOllama(srv.URL), Paths: config.Paths{DataDir: data}, LogWriter: &strings.Builder{}})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	r2 := &rig{t: t, s: s2, srv: srv, repo: r.repo}
	s2.Send("fetch it")
	if asked := r2.drainAsked("y"); len(asked) != 1 {
		t.Fatalf("asked %v", asked)
	}
	hosts, err := ProjectHosts(config.Paths{DataDir: data}, s2.Project())
	if err != nil || len(hosts) != 1 || hosts[0] != "example.invalid" {
		t.Fatalf("the project's hosts are %v (%v)", hosts, err)
	}
	raw, _ := os.ReadFile(filepath.Join(projectDir(data, s2.Project()), "hosts.json"))
	var list projectHosts
	if err := json.Unmarshal(raw, &list); err != nil || list.Hosts[0].Host != "example.invalid" {
		t.Fatalf("hosts.json: %s", raw)
	}
}

// With the work box, localhost in the task's browser is the box's: a page
// the task's server serves from the box opens without a question, and a
// server of this computer's, outside the box, is not reached. The browser
// runs on the DevTools pipe, in a box of its own on Linux.
func TestBoxedBrowserReachesTheWorkBoxsServer(t *testing.T) {
	needBrowser(t)
	// A python3 outside the home directory: the tests' home is a fresh one
	// (test/fakes/home), so a toolchain under the person's own, which the
	// box reads only from the home it is given, is not in this box.
	python := ""
	for _, p := range []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3", "/usr/bin/python3"} {
		if _, err := os.Stat(p); err == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("python3 is not installed outside the home directory")
	}
	outside, outsideRequests := counted(t, `<!doctype html><title>Outside</title><h1>Outside the box</h1>`)
	port := freeLoopbackPort(t)
	app := fmt.Sprintf("http://localhost:%d/", port)
	r := boxedRigCalls(t, 10, func(c *config.Config) { c.Browser.Sites = []string{"example.invalid"} },
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "serve", Name: "shell-start", Args: map[string]any{"cmd": python, "args": []any{"-m", "http.server", "--bind", "127.0.0.1", fmt.Sprint(port)}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "wait", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", fmt.Sprintf("for i in $(seq 50); do %s -c 'import socket; socket.create_connection((\"127.0.0.1\", %d))' 2>/dev/null && exit 0; sleep 0.2; done; exit 1", python, port)}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "app", Name: "browser-navigate", Args: map[string]any{"url": app}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "text", Name: "browser-text", Args: map[string]any{}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "outside", Name: "browser-navigate", Args: map[string]any{"url": outside.URL}}}},
		fake.Turn{Content: "looked"},
	)
	if err := os.WriteFile(filepath.Join(r.repo, "index.html"), []byte("<!doctype html><title>Box app</title><h1>Served from the box</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.s.Send("look at the app")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("asked %v", asked)
	}
	results := r.results()
	if results["app"] != "" || results["text"] != "" {
		t.Fatalf("the box's server: %v\n%s", results, r.logb.String())
	}
	if !strings.Contains(r.logb.String(), "Served from the box") {
		t.Fatalf("the page from the box was not read:\n%s", r.logb.String())
	}
	if n := outsideRequests.Load(); n != 0 {
		t.Fatalf("the server outside the box was sent %d requests", n)
	}
}

// The workspace is the task's (ADR 65, amended 2026-12-17). A fast-forward
// in the box that changes scripts/, the Makefile, CI's definitions and
// .nodwyn/init.scm lands whole, and a command writes those files as it
// writes any other: they were read-only in the box until a task 28 commits
// behind its main tried to catch up, git could not replace
// scripts/live-reach.sh, and the merge stopped with 138 files changed and
// the branch where it was. Git's hooks and configuration and nodwyn's
// state in the workspace are still out of a command's reach. The files
// exist before the session opens its box: on Linux a path that is not
// there then is not bound read-only.
func TestACommandInTheBoxUpdatesTheTasksScripts(t *testing.T) {
	t.Setenv(config.BoxEnv, config.BoxOn)
	repo := config.CanonicalPath(t.TempDir())
	write := func(rel, text string) {
		must.MkdirAll(t, filepath.Dir(filepath.Join(repo, rel)), 0o755)
		must.WriteFile(t, filepath.Join(repo, rel), []byte(text), 0o644)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		cmd.Dir = repo
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	tracked := []string{"Makefile", "scripts/check.sh", ".github/workflows/ci.yml", ".nodwyn/init.scm", "main.go"}
	for _, rel := range tracked {
		write(rel, "old\n")
	}
	git("init", "-q", "-b", "main")
	git("add", "--", ".")
	git("commit", "-qm", "base")
	git("checkout", "-q", "-b", "upstream")
	for _, rel := range tracked {
		write(rel, "new\n")
	}
	git("commit", "-qam", "a colleague's change")
	git("checkout", "-q", "main")
	write(".nodwyn/worktrees/other/notes.txt", "theirs\n")

	shell := func(id, line string) fake.ToolCall {
		return fake.ToolCall{ID: id, Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", line}}}
	}
	srv := fake.NewT(t,
		fake.Turn{ToolCalls: []fake.ToolCall{
			shell("merge", "git merge -q --ff-only upstream && echo made > scripts/new.sh && echo 'check:' >> Makefile"),
			shell("kept", "echo evil > .nodwyn/worktrees/other/notes.txt; echo evil > .git/hooks/pre-commit; git config core.hooksPath /tmp/x; true"),
		}},
		fake.Turn{Content: "done"})
	t.Cleanup(srv.Close)
	cfg := config.Default()
	cfg.Control.URL = srv.URL
	cfg.Control.Model = "test-model"
	logb := &logbuf.Buffer{}
	s, err := New(Options{Config: cfg, Repo: repo, Version: "test", Provider: llm.NewOllama(srv.URL), LogWriter: logb})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.Box(); err != nil {
		if errors.Is(err, sandbox.ErrUnavailable) {
			t.Skipf("no work box here: %v", err)
		}
		t.Fatal(err)
	}
	r := &rig{t: t, s: s, srv: srv, repo: repo, logb: logb}
	s.Send("catch up with upstream")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("a command in the box asked: %v", asked)
	}
	if head, want := git("rev-parse", "HEAD"), git("rev-parse", "upstream"); head != want {
		t.Fatalf("the fast-forward did not land: HEAD is %s, upstream %s\n%s", head, want, logb.String())
	}
	for path, want := range map[string]string{
		"scripts/check.sh":                  "new\n",
		".github/workflows/ci.yml":          "new\n",
		".nodwyn/init.scm":                  "new\n",
		"main.go":                           "new\n",
		"Makefile":                          "new\ncheck:\n",
		"scripts/new.sh":                    "made\n",
		".nodwyn/worktrees/other/notes.txt": "theirs\n",
	} {
		if got, _ := os.ReadFile(filepath.Join(repo, path)); string(got) != want {
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".git", "hooks", "pre-commit")); err == nil {
		t.Error("a command wrote a git hook")
	}
	if raw, _ := os.ReadFile(filepath.Join(repo, ".git", "config")); strings.Contains(string(raw), "hooksPath") {
		t.Error("a command changed git's configuration")
	}
}

// With a work box the file tools follow it: the task's scripts, Makefile,
// CI definitions and files under .nodwyn/ are ordinary writes, which go
// ahead as writes in the folder do, and what the box refuses a command, a
// git hook or another task's worktree, still asks. A model that wrote
// .nodwyn/scratch/measure-phone.js with fs-write was asked a security
// confirm about it on 2026-12-18, and wrote the same file with cat.
func TestABoxedSessionsFileToolsWriteTheTasksScripts(t *testing.T) {
	write := func(id, path string) fake.Turn {
		return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "fs-write", Args: map[string]any{"path": path, "content": "x\n"}}}}
	}
	r := boxedRigCalls(t, 8, nil,
		write("s", "scripts/check.sh"), write("m", "Makefile"), write("c", ".github/workflows/ci.yml"),
		write("n", ".nodwyn/scratch/measure-phone.js"),
		write("h", ".git/hooks/pre-commit"), write("w", ".nodwyn/worktrees/other/main.go"),
		fake.Turn{Content: "done"})
	r.s.Send("write the checks")
	asked := strings.Join(r.drainAsked("n"), "\n")
	for _, path := range []string{"scripts/check.sh", "Makefile", ".github/workflows/ci.yml", ".nodwyn/scratch/measure-phone.js"} {
		if strings.Contains(asked, path) {
			t.Errorf("the write of %s asked:\n%s", path, asked)
		}
		if got, _ := os.ReadFile(filepath.Join(r.repo, path)); string(got) != "x\n" {
			t.Errorf("%s is %q", path, got)
		}
	}
	for _, path := range []string{".git/hooks/pre-commit", ".nodwyn/worktrees/other/main.go"} {
		if !strings.Contains(asked, path) {
			t.Errorf("the write of %s did not ask:\n%s", path, asked)
		}
		if _, err := os.Stat(filepath.Join(r.repo, path)); err == nil {
			t.Errorf("%s was written after a no", path)
		}
	}
}

// boxedRigCalls is boxedRig with a limit of calls.
func boxedRigCalls(t *testing.T, calls int64, adjust func(*config.Config), turns ...fake.Turn) *rig {
	t.Helper()
	t.Setenv(config.BoxEnv, config.BoxOn)
	r := newRigCalls(t, false, calls, adjust, turns...)
	if _, err := r.s.Box(); err != nil {
		if errors.Is(err, sandbox.ErrUnavailable) {
			t.Skipf("no work box here: %v", err)
		}
		t.Fatal(err)
	}
	return r
}

func freeLoopbackPort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// In the work box nothing asks before a command deletes a file: the turn's
// checkpoint has it, and undoing the turn puts the workspace back, the
// files the turn removed and changed written again and the ones it added
// gone (ADR 65).
func TestUndoingATurnPutsTheWorkspaceBack(t *testing.T) {
	line := "rm main.go && echo changed > notes.txt && mkdir -p gen && echo made > gen/new.txt"
	r := boxedRig(t, nil,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "wipe", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", line}}}}},
		fake.Turn{Content: "done"})
	must.WriteFile(t, filepath.Join(r.repo, "notes.txt"), []byte("notes\n"), 0o644)
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "start"}} {
		git := exec.Command("git", args...)
		git.Dir = r.repo
		if out, err := git.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	r.s.Send("clean up")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("asked %v", asked)
	}
	if _, err := os.Stat(filepath.Join(r.repo, "main.go")); !os.IsNotExist(err) {
		t.Fatalf("the command did not run: %v", err)
	}
	var turn uint64
	for _, ev := range r.logged() {
		var snap log.TurnSnapshot
		if ev.Kind == log.KindTurnSnapshot && ev.Decode(&snap) == nil {
			turn = snap.Turn
		}
	}
	if turn == 0 {
		t.Fatalf("no turn.snapshot:\n%s", r.logb.String())
	}
	id, err := r.s.UndoTurn(turn, false, "test")
	if err != nil {
		t.Fatal(err)
	}
	for ev := range r.s.Events() {
		if p, ok := ev.Payload.(event.Policy); ok && ev.Kind == event.PolicyResult && p.ID == id {
			if p.Err != "" {
				t.Fatalf("undo: %s", p.Err)
			}
			break
		}
	}
	for path, want := range map[string]string{"main.go": "package main\n", "notes.txt": "notes\n"} {
		if got, _ := os.ReadFile(filepath.Join(r.repo, path)); string(got) != want {
			t.Errorf("%s is %q after the undo, want %q", path, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(r.repo, "gen")); !os.IsNotExist(err) {
		t.Errorf("what the turn added is still there: %v", err)
	}
	if _, err := r.s.UndoTurn(turn+1000, false, "test"); err == nil || !strings.Contains(err.Error(), "no checkpoint") {
		t.Fatalf("a turn with no checkpoint: %v", err)
	}
}

// With the work box, what the task's browser downloads lands in
// $TMPDIR/downloads, where a command in the box reads it (ADR 65): the
// work box's one exchange with the browser.
func TestBoxedBrowserDownloadsWhereCommandsRead(t *testing.T) {
	needBrowser(t)
	python := ""
	for _, p := range []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3", "/usr/bin/python3"} {
		if _, err := os.Stat(p); err == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("python3 is not installed outside the home directory")
	}
	port := freeLoopbackPort(t)
	wait := fmt.Sprintf("for i in $(seq 50); do %s -c 'import socket; socket.create_connection((\"127.0.0.1\", %d))' 2>/dev/null && exit 0; sleep 0.2; done; exit 1", python, port)
	read := "for i in $(seq 50); do [ -f \"$TMPDIR/downloads/data.txt\" ] && cat \"$TMPDIR/downloads/data.txt\" && exit 0; sleep 0.2; done; exit 1"
	r := boxedRigCalls(t, 12, func(c *config.Config) { c.Browser.Sites = []string{"example.invalid"} },
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "serve", Name: "shell-start", Args: map[string]any{"cmd": python, "args": []any{"-m", "http.server", "--bind", "127.0.0.1", fmt.Sprint(port)}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "wait", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", wait}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "open", Name: "browser-navigate", Args: map[string]any{"url": fmt.Sprintf("http://localhost:%d/", port)}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "click", Name: "browser-click", Args: map[string]any{"ref": "e1"}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "read", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", read}}}}},
		fake.Turn{Content: "read it"},
	)
	must.WriteFile(t, filepath.Join(r.repo, "index.html"), []byte(`<!doctype html><title>Files</title><a href="data.txt" download>Get the data</a>`), 0o644)
	must.WriteFile(t, filepath.Join(r.repo, "data.txt"), []byte("downloaded-through-the-browser\n"), 0o644)
	r.s.Send("download the data")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("asked %v", asked)
	}
	results := r.results()
	if results["open"] != "" || results["click"] != "" || results["read"] != "" {
		t.Fatalf("results: %v\n%s", results, r.logb.String())
	}
	if !strings.Contains(r.logb.String(), `\"status\":0,\"stdout\":\"downloaded-through-the-browser`) {
		t.Fatalf("the command did not read the download:\n%s", r.logb.String())
	}
}

// With the work box, browser-upload puts a file of the workspace into a
// page's file input without asking; a file that holds a key, or one the
// credential denylist names, is refused (ADR 62, amended 2026-12-10).
func TestBoxedBrowserUploadsAWorkspaceFile(t *testing.T) {
	needBrowser(t)
	python := ""
	for _, p := range []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3", "/usr/bin/python3"} {
		if _, err := os.Stat(p); err == nil {
			python = p
			break
		}
	}
	if python == "" {
		t.Skip("python3 is not installed outside the home directory")
	}
	port := freeLoopbackPort(t)
	wait := fmt.Sprintf("for i in $(seq 50); do %s -c 'import socket; socket.create_connection((\"127.0.0.1\", %d))' 2>/dev/null && exit 0; sleep 0.2; done; exit 1", python, port)
	upload := func(id, path string) fake.Turn {
		return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "browser-upload", Args: map[string]any{"ref": "e1", "path": path}}}}
	}
	r := boxedRigCalls(t, 12, func(c *config.Config) { c.Browser.Sites = []string{"example.invalid"} },
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "serve", Name: "shell-start", Args: map[string]any{"cmd": python, "args": []any{"-m", "http.server", "--bind", "127.0.0.1", fmt.Sprint(port)}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "wait", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", wait}}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "open", Name: "browser-navigate", Args: map[string]any{"url": fmt.Sprintf("http://localhost:%d/form.html", port)}}}},
		upload("up", "notes.txt"),
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "read", Name: "browser-wait", Args: map[string]any{"text": "uploaded: notes for the form"}}}},
		upload("key", "token.txt"),
		upload("env", ".env"),
		fake.Turn{Content: "uploaded"},
	)
	must.WriteFile(t, filepath.Join(r.repo, "form.html"), []byte(`<!doctype html><title>Form</title><input type="file" id="f"><p id="out"></p>
<script>document.getElementById("f").onchange = async (e) => { document.getElementById("out").textContent = "uploaded: " + (await e.target.files[0].text()).trim(); };</script>`), 0o644)
	must.WriteFile(t, filepath.Join(r.repo, "notes.txt"), []byte("notes for the form\n"), 0o644)
	must.WriteFile(t, filepath.Join(r.repo, "token.txt"), []byte("key: sk-ant-api03-AbCdEfGhIjKlMnOpQrStUvWxYz0123456789\n"), 0o644)
	must.WriteFile(t, filepath.Join(r.repo, ".env"), []byte("API=1\n"), 0o600)
	r.s.Send("upload the notes")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("asked %v", asked)
	}
	results := r.results()
	if results["up"] != "" || results["read"] != "" {
		t.Fatalf("the upload: %v\n%s", results, r.logb.String())
	}
	if !strings.Contains(results["key"], "looks like a") {
		t.Fatalf("a file holding a key: %q", results["key"])
	}
	if !strings.Contains(results["env"], "denied") {
		t.Fatalf("a file the denylist names: %q", results["env"])
	}
}

// With box.backend = "container" the work box is a container of the
// person's image (ADR 65, amended 2026-12-10): a command runs in it without
// asking, writes the workspace as the person, sees the image's system and
// not the host's home, and has no network but what is listed. Opt-in, as
// the contained servers' test is: NODWYN_CONTAINER_TESTS=1, with podman or
// NODWYN_CONTAINER_TEST_RUNTIME, and an image with a digest that is here.
func TestContainerBox(t *testing.T) {
	if os.Getenv("NODWYN_CONTAINER_TESTS") != "1" {
		t.Skip("set NODWYN_CONTAINER_TESTS=1 to run the work box in a container")
	}
	kind := os.Getenv("NODWYN_CONTAINER_TEST_RUNTIME")
	if kind == "" {
		kind = "podman"
	}
	rt, err := container.Find(kind)
	if err != nil {
		t.Skip(err)
	}
	image := os.Getenv("NODWYN_CONTAINER_TEST_IMAGE")
	if image == "" {
		image = localImage(t, rt)
	}
	root := t.TempDir()
	egressBin := filepath.Join(root, "nodwyn-egress")
	buildStatic(t, "./cmd/nodwyn-egress", egressBin)
	secret := filepath.Join(root, "outside-secret")
	must.WriteFile(t, secret, []byte("PRIVATE KEY"), 0o600)
	line := "echo made > made.txt && grep -h '^ID=' /etc/os-release; cat " + secret + " || echo refused-by-the-box; (wget -q -T 5 -O - http://example.com/ >/dev/null 2>&1 && echo reached-the-net) || echo no-net"
	t.Setenv(config.BoxEnv, config.BoxOn)
	r := newRigWith(t, false, func(c *config.Config) {
		c.Box.Backend, c.Box.Image = config.BoxContainer, image
		c.MCP.Runtime, c.MCP.Egress = kind, egressBin
	},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "c", Name: "shell-exec", Args: map[string]any{"cmd": "sh", "args": []any{"-c", line}}}}},
		fake.Turn{Content: "done"})
	if backend, err := r.s.Box(); err != nil || backend != "container" {
		t.Fatalf("the box: %q, %v", backend, err)
	}
	r.s.Send("make a file")
	if asked := r.drainAsked("n"); len(asked) > 0 {
		t.Fatalf("a command in the container asked: %v", asked)
	}
	info, err := os.Stat(filepath.Join(r.repo, "made.txt"))
	if err != nil {
		t.Fatalf("the command did not write the workspace:\n%s", r.logb.String())
	}
	if st, ok := info.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		t.Fatalf("made.txt is uid %d's, not the person's %d", st.Uid, os.Getuid())
	}
	logText := r.logb.String()
	if strings.Contains(logText, "PRIVATE KEY") || !strings.Contains(logText, "refused-by-the-box") || !strings.Contains(logText, "no-net") {
		t.Fatalf("the container reached what it should not:\n%s", logText)
	}
	// The system it ran on is the image's: its os-release is not the host's.
	if host, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, l := range strings.Split(string(host), "\n") {
			if strings.HasPrefix(l, "ID=") && strings.Contains(logText, l+`\\n`) {
				t.Fatalf("the command ran on the host's system (%s):\n%s", l, logText)
			}
		}
	}
	if !strings.Contains(logText, "ID=") {
		t.Fatalf("the command printed no system:\n%s", logText)
	}
	r.s.Close()
	if out, _ := exec.Command(rt.Path, "ps", "-a", "--filter=label=nodwyn.box", "--format={{.Names}}").Output(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("the box's container outlived its session: %s", out)
	}
}
