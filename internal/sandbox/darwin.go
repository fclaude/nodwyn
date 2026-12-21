//go:build darwin

package sandbox

// The macOS backend: every program runs under a Seatbelt profile
// (sandbox-exec), which everything it starts inherits, tmux's server
// included. The profile was worked out in the trial of 2026-12-10 (ADR 65):
// what it allows was found by running Go's tests, npm, pip, cargo, git in a
// worktree, tmux and neovim inside it, and what it refuses by trying each
// way out (the Keychain, the clipboard, Apple Events, launchd, the ssh
// agent, another tmux server, nodwyn's socket, DNS).
//
// macOS has no PID namespace, so the box's processes are those that carry
// MarkerEnv; and loopback is the host's, so each program starts with a rule
// refusing the ports that processes outside the box listen on, as they are
// when it starts. A shell started earlier keeps the ports it started with:
// a stated limit of this backend.

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

const sandboxExec = "/usr/bin/sandbox-exec"

type seatbelt struct {
	b       *Box
	profile string // the profile, but for the ports refused when a program starts
	proxy   string // 127.0.0.1:port, "" for none
	server  *http.Server
	tmux    string // the box's TMUX_TMPDIR: short, since a socket's path is limited

	mu        sync.Mutex
	ports     []int // the ports others listen on, as last found
	portsSeen time.Time
	known     map[procKey]bool // the box's processes, as last seen
	watching  bool
	stopped   bool
}

func openPlatform(b *Box) (platform, string, error) {
	if _, err := os.Stat(sandboxExec); err != nil {
		return nil, "", fmt.Errorf("%w: %s is missing", ErrUnavailable, sandboxExec)
	}
	probe := exec.Command(sandboxExec, "-p", "(version 1)(allow default)", "/usr/bin/true")
	if out, err := probe.CombinedOutput(); err != nil {
		// A Seatbelt profile cannot be applied inside another: nodwyn itself
		// runs in a sandbox (a box of its own, an App Sandbox).
		return nil, "", fmt.Errorf("%w: sandbox-exec cannot apply a profile here (%s): is nodwyn itself running in a sandbox?", ErrUnavailable, strings.TrimSpace(string(out)+" "+err.Error()))
	}
	s := &seatbelt{b: b}
	// A box apart does not reach /tmp, where the task's box could reach
	// its tmux directory too: its own is in its temporary directory.
	tmuxRoot := "/private/tmp"
	if b.policy.Apart {
		tmuxRoot = b.policy.Tmp
	}
	tmux, err := os.MkdirTemp(tmuxRoot, "nodwyn-box-")
	if err != nil {
		return nil, "", fmt.Errorf("sandbox: %w", err)
	}
	s.tmux = tmux
	if b.policy.Proxy != nil {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			_ = os.RemoveAll(tmux)
			return nil, "", fmt.Errorf("sandbox: the box's proxy: %w", err)
		}
		s.proxy = l.Addr().String()
		s.server = &http.Server{Handler: b.policy.Proxy, ReadHeaderTimeout: 10 * time.Second}
		go func() { _ = s.server.Serve(l) }()
	}
	s.profile = s.build()
	return s, "seatbelt", nil
}

// quote is a Seatbelt string literal.
func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

// build writes the profile. Rules are matched last-first: a later rule
// overrides an earlier one.
func (s *seatbelt) build() string {
	p := s.b.policy
	var w strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&w, format+"\n", args...) }
	paths := func(kind string, list []string) string {
		var parts []string
		for _, x := range list {
			parts = append(parts, "("+kind+" "+quote(x)+")")
		}
		return strings.Join(parts, " ")
	}
	line("(version 1)")
	line("(deny default)")
	line(`(import "system.sb")`)
	// Processes: run anything; signal and inspect only the box's own.
	line("(allow process-fork process-exec process-exec-interpreter)")
	line("(allow signal (target same-sandbox))")
	line("(allow process-info* (target same-sandbox))")
	line("(allow sysctl-read)")
	line(`(allow iokit-open (iokit-user-client-class "RootDomainUserClient"))`)
	line("(allow ipc-posix-shm-read-data ipc-posix-shm-write-data ipc-posix-shm-read-metadata ipc-posix-sem)")
	// Terminals: tmux, neovim and the PTY nodwyn hands in.
	line("(allow pseudo-tty)")
	line(`(allow file-read* file-write* file-ioctl (literal "/dev/ptmx") (regex #"^/dev/ttys[0-9]+$") (literal "/dev/tty"))`)
	line(`(allow file-read* file-write* (literal "/dev/null") (literal "/dev/zero") (literal "/dev/dtracehelper") (subpath "/dev/fd"))`)
	line(`(allow file-read* (literal "/dev/random") (literal "/dev/urandom") (literal "/dev/autofs_nowait"))`)
	// Read the system and metadata everywhere, but not people's files,
	// other temporary directories, mounted volumes or the keychains.
	line("(allow file-read-metadata)")
	line(`(allow file-read* (subpath "/"))`)
	line("(deny file-read* %s)", paths("subpath", deniedReads))
	if p.Apart {
		line("(deny file-read* %s)", paths("subpath", append([]string{"/private/tmp"}, s.b.shut...)))
	}
	line("(allow file-read-metadata)")
	var seeds, seedFiles []string
	for _, x := range s.b.seeds() {
		if info, err := os.Stat(x); err == nil && !info.IsDir() {
			seedFiles = append(seedFiles, x)
		} else {
			seeds = append(seeds, x)
		}
	}
	if len(seeds)+len(seedFiles) > 0 {
		line("(allow file-read* %s %s)", paths("subpath", seeds), paths("literal", seedFiles))
	}
	// The box's own places. /tmp is shared, as on any Mac; its sockets
	// (tmux's, launchd's) are refused by the socket rule below.
	own := []string{p.Work, p.Tmp, p.Cache, s.tmux}
	if !p.Apart {
		own = append(own, "/private/tmp")
	}
	own = append(own, s.b.gitDirs...)
	var readOnlyMounts []string
	for _, m := range p.Mounts {
		if m.Write {
			own = append(own, m.Path)
		} else {
			readOnlyMounts = append(readOnlyMounts, m.Path)
		}
	}
	line("(allow file-read* file-write* %s)", paths("subpath", own))
	if len(readOnlyMounts) > 0 {
		line("(allow file-read* %s)", paths("subpath", readOnlyMounts))
	}
	// Git's hooks and configuration, which run outside the box, and the
	// policy's protected paths are read-only to commands.
	if ro := s.b.readOnly(); len(ro) > 0 {
		line("(deny file-write* %s)", paths("subpath", ro))
	}
	if len(p.Hidden) > 0 {
		line("(deny file-read* file-write* %s)", paths("subpath", p.Hidden))
	}
	// Network: the box's own servers on loopback, and the proxy. Each
	// program adds a refusal of the ports others listen on (command). A
	// box apart has the proxy alone (command): a port it listened on
	// could be reached by a program of the task's box started later, and
	// one opened after it started (the task's own proxy, a dev server)
	// would not be among the ports it was refused.
	if !p.Apart {
		line(`(allow network-bind (local ip "localhost:*"))`)
		line(`(allow network-inbound (local ip "localhost:*"))`)
		line(`(allow network-outbound (remote ip "localhost:*"))`)
	}
	// Unix sockets: only those in the box's own places.
	// A unix-socket filter takes one path: a second is ignored.
	for _, dir := range []string{p.Work, p.Tmp, p.Cache, s.tmux} {
		line("(allow network-outbound (remote unix-socket (subpath %s)))", quote(dir))
		line("(allow network-bind (local unix-socket (subpath %s)))", quote(dir))
	}
	return w.String()
}

func (s *seatbelt) command(cmd *exec.Cmd, name string, args []string) error {
	if err := lookPath(cmd, name); err != nil {
		cmd.Err = err
	}
	var w strings.Builder
	w.WriteString(s.profile)
	// A box apart is allowed nothing on loopback for this to refuse again.
	var ports []int
	if !s.b.policy.Apart {
		ports = s.othersPorts()
	}
	if len(ports) == 1 && ports[0] == -1 {
		w.WriteString("(deny network-outbound (remote ip \"localhost:*\"))\n")
	} else if len(ports) > 0 {
		w.WriteString("(deny network-outbound")
		for _, port := range ports {
			fmt.Fprintf(&w, ` (remote ip "localhost:%d")`, port)
		}
		w.WriteString(")\n")
	}
	if s.proxy != "" {
		_, port, _ := net.SplitHostPort(s.proxy)
		fmt.Fprintf(&w, "(allow network-outbound (remote ip \"localhost:%s\"))\n", port)
	}
	cmd.Path = sandboxExec
	cmd.Args = append([]string{"sandbox-exec", "-p", w.String(), "--", name}, args...)
	return nil
}

// deniedReads are where the box reads nothing but what the profile allows
// again: people's files, other temporary directories, mounted volumes and
// the keychains.
var deniedReads = []string{"/Users", "/Volumes", "/private/var/folders", "/private/var/tmp", "/Library/Keychains", "/private/var/db/dslocal"}

// unreadable reports whether the profile keeps the box from reading dir:
// under one of deniedReads or a box apart's shut places, or hidden, and not
// under a place it allows
// again (the home directory's seeds, the workspace, its mounts and the
// box's own directories).
func (s *seatbelt) unreadable(dir string) bool {
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	p := s.b.policy
	for _, h := range p.Hidden {
		if within(h, dir) {
			return true
		}
	}
	denied := p.Apart && within("/private/tmp", dir)
	for _, d := range append(slices.Clone(deniedReads), s.b.shut...) {
		denied = denied || within(d, dir)
	}
	if !denied {
		return false
	}
	allowed := append([]string{p.Work, p.Tmp, p.Cache, s.tmux}, s.b.seeds()...)
	for _, m := range p.Mounts {
		allowed = append(allowed, m.Path)
	}
	for _, a := range allowed {
		if within(a, dir) {
			return false
		}
	}
	return true
}

// within reports whether path is dir or under it.
func within(dir, path string) bool {
	if dir == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// lookPath finds name as the program in the box will, on the PATH it is
// given, so a missing program is the same error it would be outside one.
func lookPath(cmd *exec.Cmd, name string) error {
	if strings.Contains(name, "/") {
		return nil
	}
	path := ""
	for _, kv := range cmd.Env {
		if strings.HasPrefix(kv, "PATH=") {
			path = kv[len("PATH="):]
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			dir = "."
		}
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return nil
		}
	}
	return &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func (s *seatbelt) env() []string {
	env := []string{"TMPDIR=" + s.b.policy.Tmp}
	env = append(env, proxyEnv(s.proxy)...)
	return append(env, s.b.cacheEnv()...)
}

func (s *seatbelt) tmuxDir() (string, string) { return s.tmux, s.tmux }

func (s *seatbelt) started(pid int) { s.track(pid) }

// othersPorts are the loopback ports processes outside the box listen on,
// found at most once a second: lsof's list of listening sockets, less
// those of the box's processes and the proxy's.
func (s *seatbelt) othersPorts() []int {
	s.mu.Lock()
	if time.Since(s.portsSeen) < time.Second {
		defer s.mu.Unlock()
		return s.ports
	}
	s.mu.Unlock()
	listeners, err := listening()
	if err != nil {
		// Without the list, refuse what is not certain to be the box's:
		// every port but the proxy's (the rule below allows it again).
		return []int{-1}
	}
	_, proxyPort, _ := net.SplitHostPort(s.proxy)
	mine := map[int]bool{}
	for _, pid := range s.pids() {
		mine[pid] = true
	}
	var ports []int
	for _, l := range listeners {
		if !mine[l.pid] && strconv.Itoa(l.port) != proxyPort {
			ports = append(ports, l.port)
		}
	}
	slices.Sort(ports)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ports, s.portsSeen = slices.Compact(ports), time.Now()
	return s.ports
}

type listener struct{ pid, port int }

// listening lists the TCP sockets listening on this computer that this
// account can see, by process.
func listening() ([]listener, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpn").Output()
	if err != nil && len(out) == 0 {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return nil, nil // nothing listens
		}
		return nil, err
	}
	var all []listener
	pid := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		t := sc.Text()
		switch {
		case strings.HasPrefix(t, "p"):
			pid, _ = strconv.Atoi(t[1:])
		case strings.HasPrefix(t, "n"):
			if i := strings.LastIndexByte(t, ':'); i >= 0 {
				if port, err := strconv.Atoi(t[i+1:]); err == nil {
					all = append(all, listener{pid: pid, port: port})
				}
			}
		}
	}
	return all, nil
}

// procKey is a process as the box knows it: its id and when it started,
// so an id the system gave again later is not taken for it.
type procKey struct {
	pid   int
	start int64 // microseconds
}

func keyOf(kp *unix.KinfoProc) procKey {
	t := kp.Proc.P_starttime
	return procKey{pid: int(kp.Proc.P_pid), start: int64(t.Sec)*1e6 + int64(t.Usec)}
}

// track adds a program the box started, whose descendants are the box's
// too, and watches the box's processes while any runs: the system hides
// the environment of its own programs (sh, sleep) from other processes, so
// the marker does not find those, and a process that leaves its parent is
// known only if it was seen as a descendant first.
func (s *seatbelt) track(pid int) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.pid", pid)
	if err != nil || len(procs) == 0 {
		return
	}
	s.mu.Lock()
	if s.known == nil {
		s.known = map[procKey]bool{}
	}
	s.known[keyOf(&procs[0])] = true
	watching := s.watching
	s.watching = true
	s.mu.Unlock()
	if !watching {
		go s.watch()
	}
}

// watch looks at the box's processes five times a second until none is
// left, so a descendant that is reparented once its parent ends (a daemon)
// was seen before it was.
func (s *seatbelt) watch() {
	for {
		time.Sleep(200 * time.Millisecond)
		left := s.pids()
		s.mu.Lock()
		if len(left) == 0 || s.stopped {
			s.watching = false
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

// pids are the box's processes: those it started and their descendants,
// and any of this account's whose environment carries the box's marker.
func (s *seatbelt) pids() []int {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil
	}
	marker := []byte(MarkerEnv + "=" + s.b.policy.ID)
	s.mu.Lock()
	defer s.mu.Unlock()
	alive := map[procKey]bool{}
	children := map[int][]procKey{}
	in := map[procKey]bool{}
	for i := range procs {
		k := keyOf(&procs[i])
		alive[k] = true
		children[int(procs[i].Eproc.Ppid)] = append(children[int(procs[i].Eproc.Ppid)], k)
		if k.pid == os.Getpid() {
			continue
		}
		if s.known[k] {
			in[k] = true
			continue
		}
		if _, env, ok := procArgs(k.pid); ok {
			for _, kv := range env {
				if bytes.Equal(kv, marker) {
					in[k] = true
					break
				}
			}
		}
	}
	// Descendants of the box's processes are the box's.
	queue := make([]procKey, 0, len(in))
	for k := range in {
		queue = append(queue, k)
	}
	for len(queue) > 0 {
		k := queue[0]
		queue = queue[1:]
		for _, c := range children[k.pid] {
			if !in[c] {
				in[c] = true
				queue = append(queue, c)
			}
		}
	}
	if s.known == nil {
		s.known = map[procKey]bool{}
	}
	for k := range s.known {
		if !alive[k] {
			delete(s.known, k)
		}
	}
	out := make([]int, 0, len(in))
	for k := range in {
		s.known[k] = true
		out = append(out, k.pid)
	}
	slices.Sort(out)
	return out
}

// procArgs reads a process's arguments and environment (kern.procargs2):
// argc, the executable's path, padding, argv, then the environment.
func procArgs(pid int) (argv, env [][]byte, ok bool) {
	raw, err := procArgs2(pid)
	if err != nil || len(raw) < 4 {
		return nil, nil, false
	}
	argc := int(raw[0]) | int(raw[1])<<8 | int(raw[2])<<16 | int(raw[3])<<24
	rest := raw[4:]
	i := bytes.IndexByte(rest, 0)
	if i < 0 {
		return nil, nil, false
	}
	rest = rest[i:]
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	fields := bytes.Split(rest, []byte{0})
	for _, f := range fields {
		if len(argv) < argc {
			argv = append(argv, f)
			continue
		}
		if len(f) == 0 {
			break
		}
		env = append(env, f)
	}
	return argv, env, true
}

// procArgs2 reads kern.procargs2 into a buffer of kern.argmax bytes. The
// size the kernel reports when asked first covers the arguments alone, and
// unix.SysctlRaw, which asks it, returns no environment.
func procArgs2(pid int) ([]byte, error) {
	argmax, err := unix.SysctlUint32("kern.argmax")
	if err != nil {
		return nil, err
	}
	buf := make([]byte, argmax)
	mib := [3]int32{unix.CTL_KERN, 49 /* KERN_PROCARGS2 */, int32(pid)}
	n := uintptr(len(buf))
	if _, _, errno := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&mib[0])), 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)), 0, 0); errno != 0 {
		return nil, errno
	}
	return buf[:n], nil
}

func (s *seatbelt) processes(context.Context) ([]Process, error) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}
	parent := map[int]int{}
	for _, kp := range procs {
		parent[int(kp.Proc.P_pid)] = int(kp.Eproc.Ppid)
	}
	var out []Process
	for _, pid := range s.pids() {
		argv, _, _ := procArgs(pid)
		var words []string
		for _, a := range argv {
			words = append(words, string(a))
		}
		out = append(out, Process{PID: pid, PPID: parent[pid], Command: cut(strings.Join(words, " "))})
	}
	slices.SortFunc(out, func(a, b Process) int { return a.PID - b.PID })
	return out, nil
}

func (s *seatbelt) stop(_ context.Context, pid int) error {
	if !slices.Contains(s.pids(), pid) {
		return fmt.Errorf("no process %d in the work box", pid)
	}
	_ = syscall.Kill(pid, syscall.SIGTERM)
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if !slices.Contains(s.pids(), pid) {
			return nil
		}
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	return nil
}

func (s *seatbelt) dialLoopback(ctx context.Context, port int) (net.Conn, error) {
	listeners, err := listening()
	if err != nil {
		return nil, err
	}
	mine := map[int]bool{}
	for _, pid := range s.pids() {
		mine[pid] = true
	}
	for _, l := range listeners {
		if l.port == port && mine[l.pid] {
			var d net.Dialer
			return d.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		}
	}
	return nil, fmt.Errorf("nothing in the task's work box listens on port %d", port)
}

// close stops the box's processes, those a program left running in the
// background and daemons that left their process group alike, then the
// proxy. A process that removed the marker from its own environment is not
// found: a stated limit of this backend.
func (s *seatbelt) close() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
		pids := s.pids()
		if len(pids) == 0 {
			break
		}
		for _, pid := range pids {
			_ = syscall.Kill(pid, sig)
		}
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) && len(s.pids()) > 0 {
			time.Sleep(50 * time.Millisecond)
		}
	}
	if s.server != nil {
		_ = s.server.Close()
	}
	_ = os.RemoveAll(s.tmux)
}

// WrapBrowser runs the task's browser (ADR 62) outside the work box with an
// environment of its own: Chromium's own sandbox cannot start inside a
// Seatbelt profile (the trial of 2026-12-10), and it is the stronger box
// for hostile pages. It is driven over its DevTools pipe, which no other
// program holds, and reaches the network through its proxy alone. It
// writes downloads where it is told to (Raulí's DownloadDir).
func WrapBrowser(...string) func(*exec.Cmd) error {
	return func(cmd *exec.Cmd) error {
		home, _ := os.UserHomeDir()
		cmd.Env = browserEnv(home)
		return nil
	}
}
