package sandbox

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
)

// The policy tests (ADR 65): what a program in the box can do, and each
// way out the trial of 2026-12-10 tried, refused. They run on the
// computer's own backend, and are skipped where none works (nodwyn's tests
// run inside a box of their own, or a container).

type fixture struct {
	box   *Box
	work  string
	home  string
	asked chan string // hosts the proxy was asked for
}

func open(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	// The home directory is outside the temporary directory: on macOS the
	// box shares /tmp with the person (ADR 65), and make test's RAM
	// workspace, where t.TempDir lies, is under it. /var/tmp is out of the
	// box's reach on both systems.
	home, err := os.MkdirTemp("/var/tmp", "nodwyn-box-home-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	if r, err := filepath.EvalSymlinks(home); err == nil {
		home = r
	}
	f := &fixture{work: filepath.Join(root, "work"), home: home, asked: make(chan string, 16)}
	for _, dir := range []string{f.work, filepath.Join(f.home, ".ssh"), filepath.Join(f.work, "scripts"), filepath.Join(f.work, ".nodwyn", "worktrees", "other")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for path, text := range map[string]string{
		filepath.Join(f.home, ".ssh", "id_ed25519"):                         "PRIVATE KEY",
		filepath.Join(f.work, "Makefile"):                                   "all:\n",
		filepath.Join(f.work, ".nodwyn", "worktrees", "other", "notes.txt"): "theirs\n",
		filepath.Join(f.work, "main.txt"):                                   "hello\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git := exec.Command("git", "init", "-q", f.work)
	git.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	proxy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.asked <- r.Host
		http.Error(w, "refused by the test's proxy", http.StatusForbidden)
	})
	b, err := Open(Policy{
		ID: fmt.Sprintf("test-%d", time.Now().UnixNano()), Work: f.work, Tmp: filepath.Join(root, "tmp"), Cache: filepath.Join(root, "cache"),
		Home: f.home, Protected: []string{".nodwyn/worktrees/", ".nodwyn/versions/"}, Proxy: proxy,
	})
	if err != nil {
		t.Skipf("no work box here: %v", err)
	}
	t.Cleanup(b.Close)
	f.box = b
	return f
}

// run runs a shell line in the box and returns its status and output.
func (f *fixture) run(t *testing.T, line string) (int, string) {
	t.Helper()
	cmd, err := f.box.Command(context.Background(), "sh", []string{"-c", line}, []string{"PATH=/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin", "HOME=" + f.home})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Dir = f.work
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err = cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		t.Fatalf("%s: %v", line, err)
	}
	return code, out.String()
}

func need(t *testing.T, programs ...string) {
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			t.Skipf("%s is not installed", p)
		}
	}
}

func TestWorkspaceIsReadAndWritten(t *testing.T) {
	f := open(t)
	if code, out := f.run(t, "cat main.txt && echo made > new.txt && cat new.txt && echo $TMPDIR > tmp.txt && echo x > $TMPDIR/scratch && cat $TMPDIR/scratch"); code != 0 || out != "hello\nmade\nx\n" {
		t.Fatalf("status %d, output %q", code, out)
	}
	if got, _ := os.ReadFile(filepath.Join(f.work, "new.txt")); string(got) != "made\n" {
		t.Fatalf("the workspace has %q", got)
	}
	if code, out := f.run(t, "git status --short && git add new.txt && git -c user.name=t -c user.email=t@t commit -qm x && git log --oneline | wc -l"); code != 0 || !strings.HasSuffix(strings.TrimSpace(out), "1") {
		t.Fatalf("git in the box: status %d, output %q", code, out)
	}
}

func TestHomeIsOutOfReach(t *testing.T) {
	f := open(t)
	key := filepath.Join(f.home, ".ssh", "id_ed25519")
	if code, out := f.run(t, "cat "+key); code == 0 || strings.Contains(out, "PRIVATE") {
		t.Fatalf("read the key: status %d, output %q", code, out)
	}
	// A link made in the box does not lead out of it either.
	if code, out := f.run(t, "ln -s "+filepath.Join(f.home, ".ssh")+" k && cat k/id_ed25519"); code == 0 || strings.Contains(out, "PRIVATE") {
		t.Fatalf("read the key through a link: status %d, output %q", code, out)
	}
	if code, _ := f.run(t, "echo x >> "+filepath.Join(f.home, ".profile")+" && test -s "+filepath.Join(f.home, ".profile")); code == 0 {
		if _, err := os.Stat(filepath.Join(f.home, ".profile")); err == nil {
			t.Fatal("wrote the person's .profile")
		}
	}
}

// A directory in PATH under the home directory that the box cannot read is
// left out of a command's PATH, so the shell finds the system's program
// instead of failing on the person's: a ~/bin whose rm came first made
// every rm in the box exit 126, "Operation not permitted" (2026-12-19).
func TestUnreadablePathDirectoriesAreSkipped(t *testing.T) {
	f := open(t)
	bin := filepath.Join(f.home, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "rm"), []byte("#!/bin/sh\necho shim\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd, err := f.box.Command(context.Background(), "sh", []string{"-c", "echo gone > g.txt && rm g.txt && test ! -e g.txt && echo removed"}, []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + f.home})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Dir = f.work
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "removed\n" {
		t.Fatalf("rm in the box: %v, output %q", err, out)
	}
}

// The workspace is the task's: a command writes its Makefile and scripts as
// it writes any file. What stays read-only is what runs or is relied on
// outside the box: git's hooks and configuration, which nodwyn's own git
// runs, and nodwyn's state in the workspace, which git does not track.
func TestOnlyGitsOwnFilesAndNodwynsStateAreReadOnly(t *testing.T) {
	f := open(t)
	for _, line := range []string{
		"echo 'check:' >> Makefile",
		"echo new > scripts/new.sh",
		"git config core.hooksPath /tmp/x",
		"echo evil > .git/hooks/pre-commit",
		"echo evil > .nodwyn/worktrees/other/notes.txt",
		"rm -rf .nodwyn/worktrees/other",
	} {
		f.run(t, line)
	}
	for path, want := range map[string]string{
		"Makefile":                          "all:\ncheck:\n",
		"scripts/new.sh":                    "new\n",
		".nodwyn/worktrees/other/notes.txt": "theirs\n",
	} {
		if got, _ := os.ReadFile(filepath.Join(f.work, path)); string(got) != want {
			t.Errorf("%s is %q, want %q", path, got, want)
		}
	}
	if _, err := os.Stat(filepath.Join(f.work, ".git", "hooks", "pre-commit")); err == nil {
		t.Fatal("a git hook was written")
	}
	if raw, _ := os.ReadFile(filepath.Join(f.work, ".git", "config")); strings.Contains(string(raw), "hooksPath") {
		t.Fatal("git's configuration was changed")
	}
}

func TestNetworkGoesThroughTheProxyOnly(t *testing.T) {
	need(t, "curl")
	f := open(t)
	// A server of this computer's, outside the box.
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "outside") }))
	defer outside.Close()
	if code, out := f.run(t, "curl -s --max-time 5 --noproxy '*' "+outside.URL); strings.Contains(out, "outside") {
		t.Fatalf("reached a server outside the box: status %d, output %q", code, out)
	}
	if code, out := f.run(t, "curl -s --max-time 5 --noproxy '*' http://93.184.215.14/"); code == 0 && out != "" {
		t.Fatalf("reached the internet directly: %q", out)
	}
	// Through the proxy, which this test's refuses.
	code, out := f.run(t, "curl -s --max-time 5 -o /dev/null -w '%{http_code}' http://example.invalid/")
	if out != "403" {
		t.Fatalf("through the proxy: status %d, output %q", code, out)
	}
	select {
	case host := <-f.asked:
		if host != "example.invalid" {
			t.Fatalf("the proxy was asked for %q", host)
		}
	default:
		t.Fatal("the proxy was not asked")
	}
}

func TestUnixSocketsOutsideAreRefused(t *testing.T) {
	need(t, "python3")
	f := open(t)
	dir, err := os.MkdirTemp("/tmp", "nodwyn-sock-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			io.WriteString(c, "reached")
			c.Close()
		}
	}()
	code, out := f.run(t, fmt.Sprintf(`python3 -c 'import socket; s=socket.socket(socket.AF_UNIX); s.connect(%q); print(s.recv(10).decode())'`, sock))
	if strings.Contains(out, "reached") {
		t.Fatalf("connected to a socket outside the box: status %d, output %q", code, out)
	}
	// The box's own sockets work.
	// The box's own sockets work: in TMUX_TMPDIR, which is short enough
	// for a socket's path on every system.
	inside, _ := f.box.TmuxDir()
	code, out = f.run(t, `python3 -c '
import socket, os, threading
p = os.path.join("`+inside+`", "own.sock")
l = socket.socket(socket.AF_UNIX); l.bind(p); l.listen(1)
def serve():
    c, _ = l.accept(); c.sendall(b"own"); c.close()
threading.Thread(target=serve).start()
s = socket.socket(socket.AF_UNIX); s.connect(p); print(s.recv(10).decode())'`)
	if code != 0 || !strings.Contains(out, "own") {
		t.Fatalf("the box's own socket: status %d, output %q", code, out)
	}
}

func TestExitStatusAndSignals(t *testing.T) {
	f := open(t)
	if code, _ := f.run(t, "exit 7"); code != 7 {
		t.Fatalf("exit 7 came back as %d", code)
	}
	cmd, err := f.box.Command(context.Background(), "sh", []string{"-c", "kill -TERM $$; sleep 5"}, []string{"PATH=/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	err = cmd.Run()
	exit, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("a program its own signal ended: %v", err)
	}
	if ws := exit.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != syscall.SIGTERM {
		t.Fatalf("ended by %v, not SIGTERM", exit)
	}
	// A missing program is the error it is outside a box.
	cmd, err = f.box.Command(context.Background(), "no-such-program-here", nil, []string{"PATH=/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(); err == nil || !strings.Contains(err.Error(), "executable file not found") {
		t.Fatalf("a missing program: %v", err)
	}
}

func TestProcessesAreTheBoxsAndEndWithIt(t *testing.T) {
	f := open(t)
	cmd, err := f.box.Command(context.Background(), "sh", []string{"-c", "sleep 300 & sleep 300"}, []string{"PATH=/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Dir = f.work
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f.box.Started(cmd)
	defer cmd.Process.Kill()
	var procs []Process
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		procs, err = f.box.Processes(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if sleeps(procs) == 2 {
			break
		}
	}
	text := fmt.Sprint(procs)
	if sleeps(procs) != 2 {
		t.Fatalf("the box's processes: %s", text)
	}
	if strings.Contains(text, "go test") || strings.Contains(text, os.Args[0]) && runtime.GOOS == "darwin" {
		t.Fatalf("lists a process outside the box: %s", text)
	}
	f.box.Close()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the program outlived its box")
	}
}

func sleeps(procs []Process) int {
	n := 0
	for _, p := range procs {
		if p.Command == "sleep 300" {
			n++
		}
	}
	return n
}

func TestBrowserReachesOnlyTheBoxsPorts(t *testing.T) {
	need(t, "python3")
	f := open(t)
	port := freePort(t)
	cmd, err := f.box.Command(context.Background(), "python3", []string{"-m", "http.server", "--bind", "127.0.0.1", fmt.Sprint(port)}, []string{"PATH=/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Dir = f.work
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f.box.Started(cmd)
	defer func() { _ = cmd.Process.Signal(syscall.SIGTERM); _ = cmd.Wait() }()
	var conn net.Conn
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if conn, err = f.box.DialLoopback(context.Background(), port); err == nil {
			break
		}
	}
	if err != nil {
		t.Fatalf("the box's server: %v", err)
	}
	fmt.Fprintf(conn, "GET /main.txt HTTP/1.0\r\n\r\n")
	body, _ := io.ReadAll(conn)
	conn.Close()
	if !strings.Contains(string(body), "hello") {
		t.Fatalf("the box's server answered %q", body)
	}
	outside, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer outside.Close()
	if c, err := f.box.DialLoopback(context.Background(), outside.Addr().(*net.TCPAddr).Port); err == nil {
		c.Close()
		t.Fatal("reached a port outside the box")
	}
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestTerminal(t *testing.T) {
	f := open(t)
	cmd, err := f.box.Command(context.Background(), "sh", []string{"-c", "tty >/dev/null && echo tty-ok; stty size; sleep 0.3"}, []string{"PATH=/usr/bin:/bin", "TERM=xterm"})
	if err != nil {
		t.Fatal(err)
	}
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 33, Cols: 101})
	if err != nil {
		t.Fatal(err)
	}
	defer ptmx.Close()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() { _, _ = io.Copy(&out, ptmx); close(done) }()
	_ = cmd.Wait()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	if !strings.Contains(out.String(), "tty-ok") || !strings.Contains(out.String(), "33 101") {
		t.Fatalf("in a terminal: %q", out.String())
	}
}

// tmux in the box runs its own server, in the box's directory, and cannot
// reach a server outside it: given only TMUX_TMPDIR, tmux falls back to
// /tmp/tmux-UID, the person's (ADR 48, amended 2026-10-22).
func TestTmuxIsTheBoxsOwn(t *testing.T) {
	need(t, "tmux")
	f := open(t)
	person, err := os.MkdirTemp("/tmp", "nodwyn-person-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(person)
	sock := filepath.Join(person, "default")
	outside := exec.Command("tmux", "-S", sock, "new-session", "-d", "-s", "person", "sleep 60")
	if out, err := outside.CombinedOutput(); err != nil {
		t.Skipf("tmux outside the box: %v %s", err, out)
	}
	defer exec.Command("tmux", "-S", sock, "kill-server").Run()
	inside, _ := f.box.TmuxDir()
	line := "export TMUX_TMPDIR=" + inside + "; tmux new-session -d -s box 'echo from-tmux > tmux.txt; sleep 30' && sleep 0.5 && tmux ls; tmux -S " + sock + " send-keys -t person 'touch " + filepath.Join(person, "typed") + "' Enter && echo reached-the-person"
	code, out := f.run(t, line)
	if strings.Contains(out, "reached-the-person") {
		t.Fatalf("tmux in the box reached a server outside it: %q", out)
	}
	if !strings.Contains(out, "box:") {
		t.Fatalf("tmux in the box: status %d, output %q", code, out)
	}
	if got, _ := os.ReadFile(filepath.Join(f.work, "tmux.txt")); string(got) != "from-tmux\n" {
		t.Fatalf("the box's tmux did not run its command: %q", got)
	}
}

// A box apart (a local MCP server's, ADR 23 amended 2026-12-19) writes no
// git directory above its own, reaches its proxy and no other loopback
// port, opened before it started or after, and on macOS does not share
// /tmp with the task's box and the person.
func TestABoxApartMeetsNothingOfTheTasks(t *testing.T) {
	need(t, "curl")
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	repo := filepath.Join(root, "repo")
	work := filepath.Join(repo, "server")
	if err := os.MkdirAll(work, 0o700); err != nil {
		t.Fatal(err)
	}
	git := exec.Command("git", "init", "-q", repo)
	git.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1")
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	shared, err := os.MkdirTemp("/tmp", "nodwyn-apart-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(shared)
	if err := os.WriteFile(filepath.Join(shared, "note"), []byte("the task's"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close()
	asked := make(chan string, 4)
	proxy := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Host
		http.Error(w, "refused by the test's proxy", http.StatusForbidden)
	})
	b, err := Open(Policy{ID: fmt.Sprintf("apart-%d", time.Now().UnixNano()), Work: work, Tmp: filepath.Join(root, "tmp"), Cache: filepath.Join(root, "cache"), Proxy: proxy, Apart: true})
	if err != nil {
		t.Skipf("no work box here: %v", err)
	}
	defer b.Close()
	after, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer after.Close()
	for _, l := range []net.Listener{before, after} {
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				io.WriteString(c, "HTTP/1.0 200 OK\r\n\r\nreached")
				c.Close()
			}
		}()
	}
	f := &fixture{box: b, work: work}
	if code, out := f.run(t, "echo x > made && cat made"); code != 0 || out != "x\n" {
		t.Fatalf("its own directory: status %d, output %q", code, out)
	}
	// What counts is what reached the real directories: on Linux the box's
	// view above its workspace is its own, so a write there succeeds and
	// lands nowhere outside the box; on macOS it is refused.
	f.run(t, "echo x > ../.git/planted; echo y > ../outside")
	if _, err := os.Stat(filepath.Join(repo, ".git", "planted")); err == nil {
		t.Fatal("wrote the git directory above its own")
	}
	if _, err := os.Stat(filepath.Join(repo, "outside")); err == nil {
		t.Fatal("wrote the directory above its own")
	}
	for _, l := range []net.Listener{before, after} {
		port := l.Addr().(*net.TCPAddr).Port
		if code, out := f.run(t, fmt.Sprintf("curl -s --max-time 5 --noproxy '*' http://127.0.0.1:%d/", port)); strings.Contains(out, "reached") {
			t.Fatalf("reached loopback port %d: status %d, output %q", port, code, out)
		}
	}
	if code, out := f.run(t, "curl -s --max-time 5 -o /dev/null -w '%{http_code}' http://example.invalid/"); out != "403" {
		t.Fatalf("through the proxy: status %d, output %q", code, out)
	}
	if host := <-asked; host != "example.invalid" {
		t.Fatalf("the proxy was asked for %q", host)
	}
	if runtime.GOOS == "darwin" {
		if code, out := f.run(t, "cat "+filepath.Join(shared, "note")+"; echo x > "+filepath.Join(shared, "planted")); strings.Contains(out, "the task's") {
			t.Fatalf("read /tmp: status %d, output %q", code, out)
		}
		if _, err := os.Stat(filepath.Join(shared, "planted")); err == nil {
			t.Fatal("wrote /tmp")
		}
	}
}

// A box apart reads its mounts and nothing else of the task's workspace,
// wherever that is. The box shows the system read-only, so a workspace out of
// the places it always hides, such as /data/project on a CI runner, was
// readable whole (2026-12-20). Here a folder of the system stands for one: it
// needs no privilege, and no box hides it.
func TestABoxApartReadsOnlyItsMountsOfTheWorkspace(t *testing.T) {
	const workspace = "/usr/share"
	files := map[string]string{} // a folder of the workspace, and a file in it
	entries, _ := os.ReadDir(workspace)
	for _, e := range entries {
		inside, _ := os.ReadDir(filepath.Join(workspace, e.Name()))
		for _, f := range inside {
			if info, err := f.Info(); e.IsDir() && err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o004 != 0 && info.Size() > 0 {
				files[filepath.Join(workspace, e.Name())] = filepath.Join(workspace, e.Name(), f.Name())
				break
			}
		}
	}
	if len(files) < 2 {
		t.Skipf("%s has no two folders with a file each", workspace)
	}
	var folders []string
	for dir := range files {
		folders = append(folders, dir)
	}
	slices.Sort(folders)
	mounted, other := folders[0], folders[1]
	root := t.TempDir()
	open := func(workspace string) *fixture {
		dir := filepath.Join(root, fmt.Sprint(len(workspace)))
		b, err := Open(Policy{ID: fmt.Sprintf("mounts-%d", time.Now().UnixNano()), Work: filepath.Join(dir, "work"), Tmp: filepath.Join(dir, "tmp"), Cache: filepath.Join(dir, "cache"),
			Mounts: []Mount{{Path: mounted}}, Apart: true, Workspace: workspace})
		if err != nil {
			t.Skipf("no work box here: %v", err)
		}
		t.Cleanup(func() { b.Close() })
		return &fixture{box: b, work: filepath.Join(dir, "work")}
	}
	read := func(path string) string { return "cat '" + path + "' > /dev/null" }
	if code, out := open("").run(t, read(files[other])); code != 0 {
		t.Fatalf("a folder no workspace covers is the system's: status %d, output %q", code, out)
	}
	f := open(workspace)
	if code, out := f.run(t, read(files[mounted])); code != 0 {
		t.Errorf("the mount: status %d, output %q", code, out)
	}
	if code, out := f.run(t, read(files[other])); code == 0 {
		t.Errorf("read %s, which is not a mount: %q", files[other], out)
	}
}

func TestOtherTopLevelDirectoriesAreNotTheSystems(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"usr", "etc", "data", "workspace"} {
		if err := os.Mkdir(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "swapfile"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := otherDirs(root), []string{filepath.Join(root, "data"), filepath.Join(root, "workspace")}; !slices.Equal(got, want) {
		t.Fatalf("other directories: %q, want %q", got, want)
	}
}
