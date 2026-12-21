// Package sandbox is the session's work box (ADR 65): an operating-system
// sandbox every program the model's work starts runs inside. A command
// in the box is not asked about: the kernel decides what it may reach, not a
// reading of its command line. What crosses the box's edge is a network
// connection, which goes through the session's proxy only, and the proxy
// asks about a host nobody approved for the project.
//
// The box reads the system, the workspace, the box's own temporary
// directory and caches, and the toolchains under the home directory that
// are listed below, read-only; the rest of the home directory, other
// temporary directories and nodwyn's own directories are out of its
// reach. It writes the workspace, but not what makes git or the person run
// code later (hooks, the git configuration, CI, scripts and the Makefile),
// its temporary directory and its caches. It connects to the session's
// proxy and to its own servers on loopback, and to Unix sockets in its own
// directories only, which shuts out nodwyn's daemon, the person's tmux, the
// ssh and gpg agents, docker, X11 and D-Bus.
//
// There are two backends. On macOS every program runs under a Seatbelt
// profile (sandbox-exec), which is inherited by everything it starts. On
// Linux one bubblewrap box per session holds a small init (init_linux.go),
// in namespaces of its own (user, mount, network, PID, IPC and UTS), and
// each program is started by that init on behalf of a client process on the
// host, which is what the caller sees as the program: its process id, its
// exit status and its signals. Where neither works, Open says why and how
// to fix it, and the session's commands refuse (ADR 65: no box, no
// commands).
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// MarkerEnv names the variable every program in a box carries, its value
// the box's id. On macOS it is how the box's processes are found, for the
// process list (Processes), the loopback ports they listen on, and the
// sweep when the box closes.
const MarkerEnv = "NODWYN_BOX_ID"

// ErrUnavailable is wrapped by every error Open returns because no backend
// works on this computer.
var ErrUnavailable = errors.New("no work box can run on this computer")

// Mount is a folder outside the workspace the session may use (ADR 22).
type Mount struct {
	Path  string
	Write bool
}

// Policy is what a box may reach.
type Policy struct {
	// ID marks every process of the box (MarkerEnv). It is the session's id.
	ID string
	// Work is the workspace: read and written, but for Protected.
	Work string
	// Mounts are the workspace's other folders, read or read and written.
	Mounts []Mount
	// Tmp is the box's temporary directory (TMPDIR), the session's scratch
	// directory: read and written.
	Tmp string
	// Cache holds the box's caches (Go's, npm's, pip's, cargo's), one per
	// project: read and written. The person's own caches are read-only
	// seeds, so nothing in a box can change what a build outside it uses.
	Cache string
	// Home is the person's home directory, of which only the toolchain
	// seeds (homeSeeds) are readable.
	Home string
	// Protected are paths under Work, relative and slash-separated, that
	// commands may read but not write: a trailing slash names a folder.
	// They are for what git does not track (nodwyn's own state): git
	// replaces a file it updates, so a tracked path here fails every merge
	// and checkout that changes it. Git's hooks, configuration and info
	// folder are read-only whatever this lists.
	Protected []string
	// Hidden are directories the box may not read even where the rest of
	// the system is readable: nodwyn's configuration and data, wherever
	// the session found them.
	Hidden []string
	// Proxy is the session's proxy, the box's only way out. nil leaves the
	// box with no network at all.
	Proxy http.Handler
	// Container, when set, makes the box a container instead of the
	// system's own sandbox (container.go); its proxy is the container's
	// own, and Proxy is not used.
	Container *ContainerOptions
	// Apart makes a box for a program that runs beside the task's work
	// and is not part of it: a local MCP server (ADR 23, amended
	// 2026-12-19). Its Work is a directory of its own, so no git directory
	// is looked for above it or written; it connects to no loopback port
	// but its proxy's and listens on none; and on macOS it neither reads
	// nor writes /tmp, which the task's box shares with the person. So it
	// meets the task's box nowhere but through nodwyn: on Linux every box
	// has a loopback and a /tmp of its own anyway.
	Apart bool
	// Workspace, for a box apart, is the task's workspace, of which the box
	// reads its Mounts and nothing else, wherever on the computer it is.
	Workspace string
}

// systemDirs are the top-level directories of the systems nodwyn runs on.
// A box apart reads no other one: a computer's own (/data, /workspace,
// /projects) holds people's files, the task's workspace among them.
var systemDirs = []string{
	"Applications", "Library", "System", "Users", "Volumes", "bin", "boot", "cores", "dev", "etc", "gnu", "home",
	"lib", "lib32", "lib64", "libx32", "media", "mnt", "nix", "opt", "private", "proc", "root", "run", "sbin",
	"snap", "srv", "sys", "tmp", "usr", "var",
}

// otherDirs are root's top-level directories that are not the system's.
func otherDirs(root string) []string {
	entries, _ := os.ReadDir(root)
	var dirs []string
	for _, e := range entries {
		if e.IsDir() && !slices.Contains(systemDirs, e.Name()) {
			dirs = append(dirs, filepath.Join(root, e.Name()))
		}
	}
	return dirs
}

// homeSeeds are the places under the home directory a box may read: the
// toolchains a person installs there and the read-only seeds of their
// caches. Nothing under them is written by a box.
var homeSeeds = []string{
	".pyenv", ".nvm", ".rustup", ".cargo/bin", ".cargo/registry", ".volta", ".bun/bin", ".deno/bin",
	"go/pkg/mod", "sdk", ".local/bin", ".local/share/nvim", ".local/share/pnpm",
	".gitconfig", ".config/git/config", ".config/git/ignore", ".tmux.conf", ".config/tmux", ".config/nvim",
	".cache/ms-playwright", "Library/Caches/ms-playwright",
}

// gitProtected are the parts of a git directory a box may read but not
// write: what makes git run code, or changes how it treats files. A
// worktree's own git directory lies under its common one's worktrees/,
// and is written.
var gitProtected = []string{"config", "config.worktree", "hooks/", "info/"}

// Box is a session's work box. It is safe for concurrent use.
type Box struct {
	policy  Policy
	backend string
	gitDirs []string // the workspace's git directory and its common one
	shut    []string // a box apart's: what it reads only its Mounts of

	mu     sync.Mutex
	closed bool
	impl   platform
}

// platform is a backend's side of a box.
type platform interface {
	// command makes cmd run name with args in the box.
	command(cmd *exec.Cmd, name string, args []string) error
	// env is what a program in the box sees in its environment besides
	// what the caller gives it.
	env() []string
	// tmuxDir is TMUX_TMPDIR for a program in the box, and the same
	// directory as the host sees it ("" when the box's end ends its tmux
	// servers by itself).
	tmuxDir() (inside, host string)
	// processes lists the box's processes.
	processes(ctx context.Context) ([]Process, error)
	// stop ends one of the box's processes: SIGTERM, then SIGKILL.
	stop(ctx context.Context, pid int) error
	// started is told the process id of a program the box started.
	started(pid int)
	// dialLoopback connects to a port the box listens on, on its own
	// loopback.
	dialLoopback(ctx context.Context, port int) (net.Conn, error)
	// close ends the box and every process in it.
	close()
}

// Process is one process in a box, as Processes lists it.
type Process struct {
	PID     int
	PPID    int
	Command string // its command line, cut at 300 bytes
}

// Open starts a box for p. Its error wraps ErrUnavailable when no backend
// works here, and says why and what to do.
func Open(p Policy) (*Box, error) {
	if p.ID == "" || p.Work == "" || p.Tmp == "" || p.Cache == "" {
		return nil, errors.New("sandbox: a box needs an id, a workspace, a temporary directory and a cache")
	}
	for _, dir := range []*string{&p.Work, &p.Tmp, &p.Cache} {
		resolved, err := filepath.EvalSymlinks(*dir)
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, fmt.Errorf("sandbox: %w", err)
			}
			if err := os.MkdirAll(*dir, 0o700); err != nil {
				return nil, fmt.Errorf("sandbox: %w", err)
			}
			if resolved, err = filepath.EvalSymlinks(*dir); err != nil {
				return nil, fmt.Errorf("sandbox: %w", err)
			}
		}
		*dir = resolved
	}
	// Only absolute paths go in a policy: an empty one would be the whole
	// system (Seatbelt refuses it), a relative one anything.
	p.Hidden = slices.DeleteFunc(slices.Clone(p.Hidden), func(d string) bool { return !filepath.IsAbs(d) })
	p.Mounts = slices.DeleteFunc(slices.Clone(p.Mounts), func(m Mount) bool { return !filepath.IsAbs(m.Path) })
	for i, d := range p.Hidden {
		if r, err := filepath.EvalSymlinks(d); err == nil {
			p.Hidden[i] = r
		}
	}
	for i, m := range p.Mounts {
		if r, err := filepath.EvalSymlinks(m.Path); err == nil {
			p.Mounts[i].Path = r
		}
	}
	if p.Home == "" {
		p.Home, _ = os.UserHomeDir()
	}
	if h, err := filepath.EvalSymlinks(p.Home); err == nil {
		p.Home = h
	}
	b := &Box{policy: p}
	if !p.Apart {
		b.gitDirs = gitDirs(p.Work)
	} else {
		b.shut = otherDirs("/")
		if r, err := filepath.EvalSymlinks(p.Workspace); err == nil {
			p.Workspace = r
		}
		// The whole computer cannot be shut: the server runs on it.
		if filepath.IsAbs(p.Workspace) && p.Workspace != "/" {
			b.shut = append(b.shut, p.Workspace)
		}
	}
	open := openPlatform
	if p.Container != nil {
		open = openContainer
	}
	impl, backend, err := open(b)
	if err != nil {
		return nil, err
	}
	b.impl, b.backend = impl, backend
	return b, nil
}

// Backend names the backend the box runs on: "seatbelt", "namespaces",
// "bubblewrap" or "container".
func (b *Box) Backend() string { return b.backend }

// ID is the box's id.
func (b *Box) ID() string { return b.policy.ID }

// Policy is what the box was opened with, its paths resolved.
func (b *Box) Policy() Policy { return b.policy }

// Command returns a command that runs name with args in the box, with env
// as the environment the caller chose for it (the box adds its own:
// MarkerEnv, the proxy, its temporary directory and caches). The caller
// sets its directory, input and output, process attributes and the rest as
// for any command, and may make it with a context through ctx (nil for
// none). A program the box cannot start says so when it starts.
func (b *Box) Command(ctx context.Context, name string, args []string, env []string) (*exec.Cmd, error) {
	b.mu.Lock()
	closed := b.closed
	b.mu.Unlock()
	if closed {
		return nil, errors.New("the session's work box is closed")
	}
	var cmd *exec.Cmd
	if ctx != nil {
		cmd = exec.CommandContext(ctx, name)
	} else {
		cmd = exec.Command(name)
	}
	cmd.Env = b.Env(env)
	if err := b.impl.command(cmd, name, args); err != nil {
		return nil, err
	}
	return cmd, nil
}

// Env is env with the box's own variables in place of the same names.
func (b *Box) Env(env []string) []string {
	own := b.impl.env()
	own = append(own, MarkerEnv+"="+b.policy.ID)
	names := map[string]bool{}
	for _, kv := range own {
		names[kv[:strings.IndexByte(kv, '=')]] = true
	}
	out := make([]string, 0, len(env)+len(own))
	for _, kv := range env {
		if i := strings.IndexByte(kv, '='); i > 0 && names[kv[:i]] {
			continue
		}
		if path, ok := strings.CutPrefix(kv, "PATH="); ok {
			kv = "PATH=" + b.reachablePath(path)
		}
		out = append(out, kv)
	}
	return append(out, own...)
}

// reachablePath is path less the directories a program in the box cannot
// read, where the backend says which (unreadable). A shell looks a program
// up in PATH's order, and on macOS one it finds where the box refuses to
// read fails with "Operation not permitted" instead of trying the next
// directory: a ~/bin with its own rm first in PATH made every rm in the box
// fail (2026-12-19). On Linux a hidden directory is an empty one, which the
// shell passes over.
func (b *Box) reachablePath(path string) string {
	u, ok := b.impl.(unreadable)
	if !ok {
		return path
	}
	var keep []string
	for _, dir := range filepath.SplitList(path) {
		if dir != "" && filepath.IsAbs(dir) && u.unreadable(dir) {
			continue
		}
		keep = append(keep, dir)
	}
	return strings.Join(keep, string(filepath.ListSeparator))
}

// unreadable is a backend that can say whether a directory is out of its
// box's reach.
type unreadable interface {
	unreadable(dir string) bool
}

// Started tells the box a program it made a command for has started, with
// its process id: on macOS, where processes have no namespace, the box's
// processes are those it started and their descendants. Every caller of
// Command calls it after the command starts.
func (b *Box) Started(cmd *exec.Cmd) {
	if cmd.Process != nil {
		b.impl.started(cmd.Process.Pid)
	}
}

// TmuxDir is TMUX_TMPDIR for a program in the box, and the same directory
// as the host sees it, "" when the box's end stops its tmux servers itself.
func (b *Box) TmuxDir() (inside, host string) { return b.impl.tmuxDir() }

// Processes lists the box's processes: ps for a box, where the system's
// would show every process on the computer and its arguments.
func (b *Box) Processes(ctx context.Context) ([]Process, error) {
	return b.impl.processes(ctx)
}

// Stop ends one of the box's processes, by the id Processes gave it:
// SIGTERM, then SIGKILL after two seconds. A process that is not the box's
// is refused. On macOS a command in the box cannot signal a process another
// command started, since each runs in a sandbox of its own.
func (b *Box) Stop(ctx context.Context, pid int) error {
	if pid <= 1 {
		return fmt.Errorf("no process %d in the work box", pid)
	}
	return b.impl.stop(ctx, pid)
}

// DialLoopback connects to a port the box listens on, on its loopback: the
// task's browser reaching the server the task is building, and nothing
// else on this computer's loopback.
func (b *Box) DialLoopback(ctx context.Context, port int) (net.Conn, error) {
	if port < 1 || port > 65535 {
		return nil, fmt.Errorf("no port %d", port)
	}
	return b.impl.dialLoopback(ctx, port)
}

// Close ends the box and every process in it.
func (b *Box) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	b.mu.Unlock()
	b.impl.close()
}

// readOnly are the absolute paths in the workspace and its git directories
// a box may not write, those that exist or not.
func (b *Box) readOnly() []string {
	var out []string
	add := func(root, rel string) {
		out = append(out, filepath.Join(root, filepath.FromSlash(strings.TrimSuffix(rel, "/"))))
	}
	for _, rel := range b.policy.Protected {
		if rel == ".git/" || rel == ".git" {
			continue // the git directory itself is written; its parts below are not
		}
		add(b.policy.Work, rel)
	}
	for _, dir := range b.gitDirs {
		for _, rel := range gitProtected {
			add(dir, rel)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// cut shortens a command line to what a process list shows.
func cut(s string) string {
	if len(s) > 300 {
		return s[:300] + "…"
	}
	return s
}

// exists reports whether path is there.
func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// seeds are the absolute paths under the home directory a box may read.
// Seeds are the places under the home directory the box reads and never
// writes (homeSeeds), as absolute paths. The file tools read them too, so
// the model need not go to the shell to read a module's source (ADR 65,
// amended 2026-12-19).
func (b *Box) Seeds() []string { return b.seeds() }

func (b *Box) seeds() []string {
	if b.policy.Home == "" {
		return nil
	}
	out := make([]string, 0, len(homeSeeds))
	for _, rel := range homeSeeds {
		out = append(out, filepath.Join(b.policy.Home, filepath.FromSlash(rel)))
	}
	return out
}

// gitDirs are the git directory of the workspace and its common directory,
// which for a worktree lies in the main checkout: both are written by git
// in the box (objects, refs, the index), but for gitProtected. git is the
// host's own, run outside any box, on the workspace's own files.
func gitDirs(work string) []string {
	var out []string
	for _, arg := range []string{"--absolute-git-dir", "--git-common-dir"} {
		cmd := exec.Command("git", "rev-parse", arg)
		cmd.Dir = work
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "HOME=" + os.Getenv("HOME")}
		raw, err := cmd.Output()
		if err != nil {
			return out
		}
		dir := strings.TrimSpace(string(raw))
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(work, dir)
		}
		if resolved, err := filepath.EvalSymlinks(dir); err == nil && !slices.Contains(out, resolved) {
			out = append(out, resolved)
		}
	}
	return out
}

// proxyEnv points a program's HTTP clients at the proxy.
func proxyEnv(addr string) []string {
	if addr == "" {
		return nil
	}
	u := "http://" + addr
	return []string{"HTTP_PROXY=" + u, "HTTPS_PROXY=" + u, "http_proxy=" + u, "https_proxy=" + u, "ALL_PROXY=" + u, "all_proxy=" + u, "NO_PROXY=", "no_proxy="}
}

// cacheEnv sends the tools' caches to the box's own, with the person's Go
// module download cache as a read-only first source of modules.
func (b *Box) cacheEnv() []string {
	c, h := b.policy.Cache, b.policy.Home
	env := []string{
		"GOCACHE=" + filepath.Join(c, "go-build"),
		"GOMODCACHE=" + filepath.Join(c, "gomod"),
		"GOTOOLCHAIN=local",
		"npm_config_cache=" + filepath.Join(c, "npm"),
		"PIP_CACHE_DIR=" + filepath.Join(c, "pip"),
		"CARGO_HOME=" + filepath.Join(c, "cargo"),
		"XDG_CACHE_HOME=" + filepath.Join(c, "xdg"),
	}
	if h != "" {
		env = append(env, "GOPROXY=file://"+filepath.Join(h, "go", "pkg", "mod", "cache", "download")+",https://proxy.golang.org",
			"RUSTUP_HOME="+filepath.Join(h, ".rustup"))
		for _, dir := range []string{filepath.Join(h, ".cache", "ms-playwright"), filepath.Join(h, "Library", "Caches", "ms-playwright")} {
			if _, err := os.Stat(dir); err == nil {
				env = append(env, "PLAYWRIGHT_BROWSERS_PATH="+dir)
				break
			}
		}
	}
	return env
}
