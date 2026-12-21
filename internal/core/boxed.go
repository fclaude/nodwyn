package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/container"
	"github.com/fclaude/nodwyn/internal/egress"
	"github.com/fclaude/nodwyn/internal/mcp"
	"github.com/fclaude/nodwyn/internal/prim"
	"github.com/fclaude/nodwyn/internal/sandbox"
)

// Boxed MCP servers (ADR 23, amended 2026-12-19): a local server that names
// a program of this computer, not an image, runs in a work box of its own
// (internal/sandbox, Policy.Apart), with the isolation the task's box gives
// a command, and no container runtime. It reads the system and the
// toolchains under the home directory; it writes a temporary directory and
// caches of its own, one per project and server, and the workspace folders
// its entry lists, as it lists them; it does not read the rest of the home
// directory, nodwyn's directories, the task's workspace or the task's box.
// Its only way out is a proxy of its own, which lets through the hosts of
// its network list alone, asks nobody and reports every attempt
// (mcp.egress): the task's hosts are not its, and its hosts are not the
// task's. Where no box can run it is not started, and nothing runs it
// without one. What it is sent and what it answers cross the guard as a
// contained server's do (mcp.go): its destination is mcp:NAME.

// boxedEnv is what a boxed server gets of nodwyn's environment: what finds
// its program and the toolchains, and the locale. The box adds its own
// (its temporary directory, caches and proxy); the credential, if any, is
// added by name.
var boxedEnv = []string{"PATH", "HOME", "LANG", "LC_ALL", "USER"}

// openServerBox opens a boxed server's box; a test makes it fail as it
// does where no box can run.
var openServerBox = sandbox.Open

// boxedStart is how one boxed server is started: by a session, or for
// inspection from Connections.
type boxedStart struct {
	paths   config.Paths
	repo    string // the workspace its mounts are in
	project string // whose caches it uses
	id      string // the session's id, or the inspection's
	inject  func(*exec.Cmd) error
	egress  *egressRecorder // nil records nothing
}

// boxedServer is a running boxed server.
type boxedServer struct {
	box     *sandbox.Box
	cmd     *exec.Cmd
	in      io.WriteCloser
	tail    *container.Tail
	tmp     string
	exited  chan struct{}
	waitErr error
	egress  *egressRecorder
}

// mcpBoxCache is where a boxed server keeps its caches (npm's, pip's, Go's)
// from one task to the next: one folder per project and server, in the
// person's cache directory beside the task boxes' (boxCache) and not inside
// one, so a server and the task's commands cannot change what the other
// builds or runs, and a server does not carry one project's files to
// another.
func mcpBoxCache(project, name string) string {
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	key := "none"
	if project != "" {
		key = filepath.Base(projectDir("x", project))
	}
	return filepath.Join(base, "nodwyn", "mcp", key+"-"+name)
}

// startBoxed opens the server's box, starts its program in it and opens
// its MCP conversation on the program's standard input and output.
func startBoxed(ctx context.Context, server config.MCPServer, o boxedStart) (_ *boxedServer, _ *mcp.Client, err error) {
	resolved, err := workspaceMounts(o.repo, server)
	if err != nil {
		return nil, nil, err
	}
	var mounts []sandbox.Mount
	for _, m := range resolved {
		mounts = append(mounts, sandbox.Mount{Path: m.src, Write: m.write})
	}
	cache := mcpBoxCache(o.project, server.Name)
	if err := os.MkdirAll(cache, 0o700); err != nil {
		return nil, nil, err
	}
	// Its temporary directory, also its working directory, is in its
	// cache folder, out of the task's box's reach on both systems (a
	// session's scratch can be under /tmp, which the task's box shares on
	// macOS); a crashed session's is swept a week later, as scratch is.
	sweepScratch(cache)
	tmp, err := makeScratchIn(cache, o.id)
	if err != nil {
		return nil, nil, err
	}
	b := &boxedServer{tmp: tmp, tail: container.NewTail(8 << 10), exited: make(chan struct{}), egress: o.egress}
	defer func() {
		if err != nil {
			b.close()
		}
	}()
	// No network list, no proxy: a box without one reaches nothing.
	var proxy http.Handler
	if len(server.Network) > 0 {
		report := func(egress.Report) {}
		if o.egress != nil {
			report = o.egress.report
		}
		p, err := egress.New(server.Network, report)
		if err != nil {
			return nil, nil, err
		}
		proxy = p
	}
	b.box, err = openServerBox(sandbox.Policy{
		ID: "mcp-" + server.Name + "-" + o.id, Work: tmp, Tmp: tmp, Cache: cache, Mounts: mounts,
		Hidden: privateDirs(o.paths), Proxy: proxy, Apart: true, Workspace: o.repo,
	})
	if errors.Is(err, sandbox.ErrUnavailable) {
		return nil, nil, unavailable{fmt.Errorf("a boxed server runs only in a work box, and none can run here: %w", err)}
	}
	if err != nil {
		return nil, nil, err
	}
	env := prim.ScrubEnv(boxedEnv)
	if proxy != nil {
		// Node's fetch takes the proxy from the environment only when asked.
		env = append(env, "NODE_USE_ENV_PROXY=1")
	}
	cmd, err := b.box.Command(context.Background(), server.Command, server.Args, env)
	if err != nil {
		return nil, nil, err
	}
	cmd.Dir = tmp
	if o.inject != nil {
		if err := o.inject(cmd); err != nil {
			return nil, nil, err
		}
	}
	if b.in, err = cmd.StdinPipe(); err != nil {
		return nil, nil, err
	}
	cmd.Stderr = b.tail
	// Its output is a pipe of our own rather than StdoutPipe, which Wait
	// closes: what the server wrote just before it exited is still read.
	out, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	cmd.Stdout = w
	err = cmd.Start()
	w.Close()
	if err != nil {
		out.Close()
		return nil, nil, fmt.Errorf("%s did not start in its box: %w", server.Command, err)
	}
	b.box.Started(cmd)
	b.cmd = cmd
	go func() {
		b.waitErr = cmd.Wait()
		close(b.exited)
	}()
	return b, mcp.NewStdio(b.in, out, b.ended), nil
}

// ended says why the server's output ended.
func (b *boxedServer) ended() error {
	select {
	case <-b.exited:
	case <-time.After(5 * time.Second):
		return errors.New("the server is still running")
	}
	if b.waitErr != nil {
		return fmt.Errorf("the server stopped: %w", b.waitErr)
	}
	return errors.New("the server stopped")
}

func (b *boxedServer) stderr() string { return b.tail.String() }

// close ends the server: its input first, which ends a well-behaved one,
// then its box and whatever still runs in it, then its temporary directory.
func (b *boxedServer) close() {
	if b.in != nil {
		b.in.Close()
	}
	if b.cmd != nil {
		select {
		case <-b.exited:
		case <-time.After(2 * time.Second):
		}
	}
	if b.box != nil {
		b.box.Close()
	}
	if b.cmd != nil {
		select {
		case <-b.exited:
		case <-time.After(5 * time.Second):
			// What started it outlived its box: on Linux the client
			// process that relays to the box's init.
			_ = b.cmd.Process.Kill()
			<-b.exited
		}
	}
	removeScratch(b.tmp)
	if b.egress != nil {
		b.egress.close()
	}
}
