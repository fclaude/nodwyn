//go:build linux

package sandbox

// The Linux backend: one box per session, in user, mount, network, PID, IPC
// and UTS namespaces of its own, made by nodwyn itself (ns_linux.go) or,
// where that is refused and bubblewrap is installed, by bubblewrap, holding
// a small init (init_linux.go). The system is read-only in it; the home directory, /run,
// /var/tmp and /tmp are empty but for what is bound in; the network is a
// loopback of its own, from which the init forwards one port to the
// session's proxy on the host. Every process in it dies with it.
//
// A program runs in the box through a client process on the host
// (client_linux.go), which hands the init its standard input and output
// and the program's arguments, relays signals to it, and exits as the
// program does. The caller sees the client as the program.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// boxProxyPort is the port the init forwards to the proxy, on the box's own
// loopback, where nothing else can have taken it.
const boxProxyPort = 3128

type bubblewrap struct {
	b      *Box
	dir    string // the host's directory for the box: tmp/ is its /tmp, io/ its sockets
	ctl    string // the init's control socket, as the host sees it
	self   string // this program, which is the client and, in the box, the init
	server *http.Server

	cmd    *exec.Cmd     // what made the box: nodwyn's setup, or bubblewrap
	exited chan struct{} // closed when it has ended
	stderr *lockedBuffer
}

func openPlatform(b *Box) (platform, string, error) {
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err != nil {
		return nil, "", fmt.Errorf("sandbox: this program: %w", err)
	}
	dir, err := os.MkdirTemp("", "nodwyn-box-")
	if err != nil {
		return nil, "", fmt.Errorf("sandbox: %w", err)
	}
	s := &bubblewrap{b: b, dir: dir, ctl: filepath.Join(dir, "io", "ctl.sock"), self: self}
	ok := false
	defer func() {
		if !ok {
			s.close()
		}
	}()
	for _, sub := range []string{"tmp", "io", "root"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o700); err != nil {
			return nil, "", fmt.Errorf("sandbox: %w", err)
		}
	}
	if b.policy.Proxy != nil {
		l, err := net.Listen("unix", filepath.Join(dir, "io", "proxy.sock"))
		if err != nil {
			return nil, "", fmt.Errorf("sandbox: the box's proxy: %w", err)
		}
		s.server = &http.Server{Handler: b.policy.Proxy, ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = s.server.Serve(l) }()
	}
	// nodwyn's own namespaces first; bubblewrap where they are refused (an
	// AppArmor profile lets bubblewrap make user namespaces where Ubuntu
	// 24.04 refuses them to other programs).
	nsErr := fmt.Errorf("%w: nodwyn's own namespaces were not tried", ErrUnavailable)
	if !forceBubblewrap {
		nsErr = s.start(s.namespaces())
	}
	if nsErr == nil {
		ok = true
		return s, "namespaces", nil
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, "", fmt.Errorf("%w; bubblewrap is not installed either (the bubblewrap package)", nsErr)
	}
	if err := s.start(s.bubblewrap(bwrap, true)); err != nil {
		// bubblewrap before 0.8 has no --disable-userns: try once without.
		if !strings.Contains(s.stderr.String(), "disable-userns") {
			return nil, "", fmt.Errorf("%w; and with bubblewrap: %v", nsErr, err)
		}
		if err := s.start(s.bubblewrap(bwrap, false)); err != nil {
			return nil, "", fmt.Errorf("%w; and with bubblewrap: %v", nsErr, err)
		}
	}
	ok = true
	return s, "bubblewrap", nil
}

// start runs the command that makes the box and waits for its init to
// listen. It is started, and waited for, on a thread of its own that never
// ends, since the kernel ends a child whose parent dies (Pdeathsig) when the
// thread that started it does, not the process.
func (s *bubblewrap) start(cmd *exec.Cmd) error {
	s.exited, s.stderr = make(chan struct{}), &lockedBuffer{}
	started := make(chan error, 1)
	exited := s.exited
	go func() {
		runtime.LockOSThread() // never unlocked: the thread goes with the box
		cmd.Stdout, cmd.Stderr = s.stderr, s.stderr
		if err := cmd.Start(); err != nil {
			started <- err
			close(exited)
			return
		}
		s.cmd = cmd
		started <- nil
		_ = cmd.Wait()
		close(exited)
	}()
	if err := <-started; err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	deadline := time.After(10 * time.Second)
	for {
		if c, err := net.Dial("unix", s.ctl); err == nil {
			c.Close()
			return nil
		}
		select {
		case <-exited:
			msg := strings.TrimSpace(s.stderr.String())
			hint := ""
			if strings.Contains(msg, "ermission denied") || strings.Contains(msg, "not permitted") || strings.Contains(msg, "No permissions") {
				hint = "; unprivileged user namespaces may be turned off (sysctl kernel.unprivileged_userns_clone, or Ubuntu's kernel.apparmor_restrict_unprivileged_userns, which an AppArmor profile for bwrap allows), or nodwyn itself runs in a container that forbids them"
			}
			s.cmd = nil
			return fmt.Errorf("%w: the box could not be made: %s%s", ErrUnavailable, msg, hint)
		case <-deadline:
			return fmt.Errorf("%w: the box's init did not start within 10 seconds: %s", ErrUnavailable, s.stderr.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// steps are the box's mounts after the system, read-only, and a /dev and
// /proc of its own: in order, a later one covering an earlier one.
func (s *bubblewrap) steps() []mountStep {
	p := s.b.policy
	var st []mountStep
	for _, dir := range []string{"/home", "/root", "/run", "/var/tmp", "/mnt", "/media", "/srv"} {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			st = append(st, mountStep{Kind: "tmpfs", Dst: dir})
		}
	}
	st = append(st, mountStep{Kind: "bind", Src: filepath.Join(s.dir, "tmp"), Dst: "/tmp"})
	for _, hidden := range p.Hidden {
		if info, err := os.Stat(hidden); err == nil && info.IsDir() && !underAny(hidden, "/home", "/root", "/run", "/tmp", "/var/tmp") {
			st = append(st, mountStep{Kind: "tmpfs", Dst: hidden})
		}
	}
	for _, seed := range s.b.seeds() {
		st = append(st, mountStep{Kind: "ro-bind", Src: seed, Dst: seed, Try: true})
	}
	for _, dir := range []string{p.Cache, p.Tmp, p.Work} {
		st = append(st, mountStep{Kind: "bind", Src: dir, Dst: dir})
	}
	for _, m := range p.Mounts {
		kind := "ro-bind"
		if m.Write {
			kind = "bind"
		}
		st = append(st, mountStep{Kind: kind, Src: m.Path, Dst: m.Path, Try: true})
	}
	for _, dir := range s.b.gitDirs {
		st = append(st, mountStep{Kind: "bind", Src: dir, Dst: dir})
	}
	for _, ro := range s.b.readOnly() {
		st = append(st, mountStep{Kind: "ro-bind", Src: ro, Dst: ro, Try: true})
	}
	return append(st,
		mountStep{Kind: "ro-bind", Src: s.self, Dst: "/run/box/init"},
		mountStep{Kind: "bind", Src: filepath.Join(s.dir, "io"), Dst: "/run/box-io"},
	)
}

// namespaces is the command that makes the box with nodwyn's own
// namespaces (ns_linux.go).
func (s *bubblewrap) namespaces() *exec.Cmd {
	return setupCommand(s.self, nsPlan{
		Base: filepath.Join(s.dir, "root"), Steps: s.steps(), Net: true, NoUserns: true,
		Env:  []string{"PATH=/usr/local/bin:/usr/bin:/bin"},
		Argv: []string{"/run/box/init", initFlag, "/run/box-io"},
	})
}

// bubblewrap is the command that makes it with bubblewrap.
func (s *bubblewrap) bubblewrap(bwrap string, noUserns bool) *exec.Cmd {
	cmd := exec.Command(bwrap, s.args(noUserns)...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	return cmd
}

// args are bubblewrap's arguments, in the order it applies them: a later
// mount covers an earlier one.
func (s *bubblewrap) args(noUserns bool) []string {
	a := []string{
		"--unshare-user", "--unshare-pid", "--unshare-net", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup-try",
		"--die-with-parent", "--new-session",
	}
	if noUserns {
		// Nothing in the work box makes a user namespace of its own, in
		// which it would have the privileges to undo the box's mounts.
		a = append(a, "--disable-userns")
	}
	a = append(a, "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc")
	for _, st := range s.steps() {
		switch {
		case st.Kind == "tmpfs":
			a = append(a, "--tmpfs", st.Dst)
		case st.Kind == "bind" && st.Try:
			a = append(a, "--bind-try", st.Src, st.Dst)
		case st.Kind == "bind":
			a = append(a, "--bind", st.Src, st.Dst)
		case st.Try:
			a = append(a, "--ro-bind-try", st.Src, st.Dst)
		default:
			a = append(a, "--ro-bind", st.Src, st.Dst)
		}
	}
	return append(a,
		"--chdir", "/",
		"--clearenv", "--setenv", "PATH", "/usr/local/bin:/usr/bin:/bin",
		"/run/box/init", initFlag, "/run/box-io",
	)
}

func underAny(path string, dirs ...string) bool {
	for _, d := range dirs {
		if path == d || strings.HasPrefix(path, d+"/") {
			return true
		}
	}
	return false
}

func (s *bubblewrap) command(cmd *exec.Cmd, name string, args []string) error {
	if err := lookPath(cmd, name); err != nil {
		cmd.Err = err
	}
	cmd.Path = s.self
	cmd.Args = append([]string{s.self, runFlag, s.ctl, "--", name}, args...)
	return nil
}

// lookPath finds name as the program in the box will, on the PATH it is
// given, so a missing program is the same error it would be outside one.
func lookPath(cmd *exec.Cmd, name string) error {
	if strings.Contains(name, "/") {
		return nil
	}
	if _, err := lookPathIn(name, cmd.Env); err != nil {
		return &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	return nil
}

func (s *bubblewrap) env() []string {
	env := []string{"TMPDIR=" + s.b.policy.Tmp}
	if s.server != nil {
		env = append(env, proxyEnv(fmt.Sprintf("127.0.0.1:%d", boxProxyPort))...)
	}
	return append(env, s.b.cacheEnv()...)
}

// started: the box's processes are those of its PID namespace.
func (s *bubblewrap) started(int) {}

// tmuxDir: the box's /tmp is its own, and its tmux servers end with it.
func (s *bubblewrap) tmuxDir() (string, string) { return "/tmp", "" }

func (s *bubblewrap) processes(ctx context.Context) ([]Process, error) {
	conn, r, err := s.request(ctx, request{Op: "ps"})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	var rep reply
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return nil, err
	}
	if rep.Error != "" {
		return nil, errors.New(rep.Error)
	}
	return rep.Processes, nil
}

func (s *bubblewrap) stop(ctx context.Context, pid int) error {
	conn, r, err := s.request(ctx, request{Op: "stop", PID: pid})
	if err != nil {
		return err
	}
	defer conn.Close()
	var rep reply
	if err := json.NewDecoder(r).Decode(&rep); err != nil {
		return err
	}
	if rep.Error != "" {
		return errors.New(rep.Error)
	}
	return nil
}

func (s *bubblewrap) dialLoopback(ctx context.Context, port int) (net.Conn, error) {
	conn, r, err := s.request(ctx, request{Op: "dial", Port: port})
	if err != nil {
		return nil, err
	}
	// The reply is one line; what follows is the connection's.
	line, err := r.ReadString('\n')
	if err != nil {
		conn.Close()
		return nil, err
	}
	var rep reply
	if err := json.Unmarshal([]byte(line), &rep); err != nil || rep.Error != "" {
		conn.Close()
		if rep.Error != "" {
			return nil, errors.New(rep.Error)
		}
		return nil, err
	}
	return conn, nil
}

// request sends one request to the init and returns the connection with a
// reader that reads byte by byte, so nothing past the reply is taken.
func (s *bubblewrap) request(ctx context.Context, req request) (net.Conn, *bufio.Reader, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", s.ctl)
	if err != nil {
		return nil, nil, fmt.Errorf("the session's work box: %w", err)
	}
	raw, _ := json.Marshal(req)
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, bufio.NewReaderSize(oneByte{conn}, 16), nil
}

// oneByte reads at most one byte at a time.
type oneByte struct{ r io.Reader }

func (o oneByte) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return o.r.Read(p)
}

// close ends the box: bubblewrap's end ends its PID namespace, and every
// process in it with it.
func (s *bubblewrap) close() {
	if s.cmd != nil && s.cmd.Process != nil {
		_ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL)
		_ = s.cmd.Process.Kill()
		select {
		case <-s.exited:
		case <-time.After(5 * time.Second):
		}
	}
	if s.server != nil {
		_ = s.server.Close()
	}
	_ = os.RemoveAll(s.dir)
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.buf.Len() < 64<<10 {
		l.buf.Write(p)
	}
	return len(p), nil
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// WrapBrowser runs the task's browser (ADR 62) in a box of its own: the
// system read-only, its profile and nothing else of the home directory, a
// /tmp of its own, and its own PID namespace, so a page cannot read the
// workspace, and a command in the work box cannot read the browser's
// profile. It shares the host's network, which it reaches through its
// proxy alone (--proxy-server, with loopback sent there too), and keeps
// Chromium's own sandbox, which makes user namespaces of its own: the
// browser box does not forbid them, as the work box does.
//
// exchange are the folders the browser shares with the work box, the only
// ones it writes besides its profile: where it saves downloads, and where an
// upload's copy waits for it.
func WrapBrowser(exchange ...string) func(*exec.Cmd) error {
	return func(cmd *exec.Cmd) error { return wrapBrowser(cmd, exchange) }
}

func wrapBrowser(cmd *exec.Cmd, exchange []string) error {
	home, _ := os.UserHomeDir()
	if h, err := filepath.EvalSymlinks(home); err == nil {
		home = h
	}
	read, profile := browserPaths(cmd, home)
	if profile == "" {
		return errors.New("sandbox: the browser's command names no profile")
	}
	var steps []mountStep
	for _, dir := range []string{"/home", "/root", "/run", "/var/tmp", "/tmp", "/mnt", "/media", "/srv"} {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			steps = append(steps, mountStep{Kind: "tmpfs", Dst: dir})
		}
	}
	for _, p := range read {
		steps = append(steps, mountStep{Kind: "ro-bind", Src: p, Dst: p})
	}
	steps = append(steps, mountStep{Kind: "bind", Src: profile, Dst: profile})
	for _, dir := range exchange {
		steps = append(steps, mountStep{Kind: "bind", Src: dir, Dst: dir})
	}
	// Its home is its profile: what Chromium keeps there (~/.pki) goes with
	// the profile, and the person's home is not in the box.
	env := browserEnv(profile)
	argv := append([]string{cmd.Path}, cmd.Args[1:]...)
	self, err := os.Executable()
	if err == nil {
		self, err = filepath.EvalSymlinks(self)
	}
	if err == nil && ownNamespaces(self) {
		// The root is built on a folder in the profile, which goes with it.
		base := filepath.Join(profile, ".box-root")
		if err := os.MkdirAll(base, 0o700); err != nil {
			return err
		}
		setup := setupCommand(self, nsPlan{Base: base, Steps: steps, Env: env, Argv: argv})
		cmd.Path, cmd.Args, cmd.Env = setup.Path, setup.Args, setup.Env
		attr := setup.SysProcAttr
		if cmd.SysProcAttr != nil {
			attr.Setpgid = cmd.SysProcAttr.Setpgid
		}
		cmd.SysProcAttr = attr
		return nil
	}
	bwrap, err := exec.LookPath("bwrap")
	if err != nil {
		return fmt.Errorf("%w: this computer refuses nodwyn's own namespaces and bubblewrap is not installed (the bubblewrap package)", ErrUnavailable)
	}
	a := []string{"--unshare-user", "--unshare-pid", "--unshare-ipc", "--unshare-uts", "--unshare-cgroup-try",
		"--die-with-parent", "--new-session", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/dev/shm"}
	for _, st := range steps {
		switch st.Kind {
		case "tmpfs":
			a = append(a, "--tmpfs", st.Dst)
		case "bind":
			a = append(a, "--bind", st.Src, st.Dst)
		default:
			a = append(a, "--ro-bind", st.Src, st.Dst)
		}
	}
	a = append(a, "--clearenv")
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		a = append(a, "--setenv", k, v)
	}
	a = append(a, "--")
	a = append(a, argv...)
	cmd.Path = bwrap
	cmd.Args = append([]string{"bwrap"}, a...)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	return nil
}

// nsOnce and nsWorks say whether this computer lets nodwyn make its own
// namespaces, found once by making an empty box.
var (
	nsOnce  sync.Once
	nsWorks bool
)

// ownNamespaces reports whether nodwyn's own namespaces can be made here:
// the browser's box is started by Raulí, after this, so it cannot fall back
// to bubblewrap when they fail, as the work box does.
func ownNamespaces(self string) bool {
	nsOnce.Do(func() {
		if forceBubblewrap {
			return
		}
		base, err := os.MkdirTemp("", "nodwyn-ns-probe-")
		if err != nil {
			return
		}
		defer os.RemoveAll(base)
		probe := setupCommand(self, nsPlan{Base: base, Env: []string{"PATH=/usr/bin:/bin"}, Argv: []string{"true"}})
		nsWorks = probe.Run() == nil
	})
	return nsWorks
}

// forceBubblewrap makes the boxes bubblewrap's, as on a computer that
// refuses nodwyn's own namespaces: for the tests of that path.
var forceBubblewrap bool

// profileOf is the profile a browser's command names (--user-data-dir).
func profileOf(args []string) string {
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "--user-data-dir="); ok {
			return v
		}
	}
	return ""
}

// browserPaths are what the browser box reads besides the system: the
// browser itself where it lies under the home directory (Playwright's), and
// its profile, which it also writes.
func browserPaths(cmd *exec.Cmd, home string) (read []string, profile string) {
	profile = profileOf(cmd.Args)
	if exe, err := filepath.EvalSymlinks(cmd.Path); err == nil && home != "" && strings.HasPrefix(exe, home+string(filepath.Separator)) {
		// The browser's whole folder: its libraries and resources sit
		// beside it.
		read = append(read, filepath.Dir(exe))
	}
	return read, profile
}
