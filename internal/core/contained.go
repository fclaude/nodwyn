package core

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/container"
	"github.com/fclaude/nodwyn/internal/egress"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/mcp"
	"github.com/fclaude/nodwyn/internal/redact"
)

// Contained MCP servers (ADR 23 W3b): nodwyn runs the server in a
// container from an image pinned by digest that is already here, with no
// host environment, no capability and only the workspace folders the
// person listed; with no network list it has no network at all, and with
// one its only way out is nodwyn's egress proxy, which lets through those
// hosts alone and reports every attempt (mcp.egress). The MCP conversation
// is the container's standard input and output. A credential goes in as
// one environment variable, and only if its class is bound for every host
// on the list at that position. The container is removed when the session
// closes. A boxed server (boxed.go) is started differently and connected,
// checked and closed here as a contained one is.

// containedStartTimeout bounds starting the containers and reading the
// tool list: a cold start of a server's runtime can take a while.
const containedStartTimeout = 60 * time.Second

// maxEgressRecords is how many proxy reports a session records for one
// server; the rest are counted.
const maxEgressRecords = 1000

// localDest is the destination a local server's tools send to, as the
// guard names it: the server nodwyn runs, in its container or its box,
// mcp:NAME (ADR 22 §4), not a host.
func localDest(server config.MCPServer) string { return "mcp:" + server.Name }

// localPhrase says where a local server's arguments go, for a confirm and
// the tool's description.
func localPhrase(server config.MCPServer) string {
	network := "none"
	if hosts := server.NetworkHosts(); len(hosts) > 0 {
		network = strings.Join(hosts, ", ")
	}
	kind := "contained"
	if server.Boxed() {
		kind = "boxed"
	}
	return "the " + kind + " server " + server.Name + " (network: " + network + ")"
}

// ContainerRuntime finds the runtime contained servers run with: the one
// the options give (tests, embedders), or the one config.toml names, or
// podman, or docker.
func ContainerRuntime(o Options) (container.Runtime, error) {
	if o.Containers != nil {
		return *o.Containers, nil
	}
	return container.Find(o.Config.MCP.Runtime)
}

// EgressBinary finds nodwyn-egress, the proxy a contained server with a
// network list reaches the network through: [mcp] egress in config.toml,
// or next to the nodwyn executable (in the macOS app, the one built for
// the virtual machine's Linux, nodwyn-egress-linux-ARCH).
func EgressBinary(c config.MCP) (string, error) {
	candidates := []string{c.Egress}
	if c.Egress == "" {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		dir := filepath.Dir(exe)
		candidates = []string{filepath.Join(dir, "nodwyn-egress"), filepath.Join(dir, "nodwyn-egress-linux-"+runtime.GOARCH)}
	}
	for _, path := range candidates {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			return path, nil
		}
	}
	return "", fmt.Errorf("nodwyn-egress is not at %s: make build puts it next to nodwyn, or set [mcp] egress in config.toml", candidates[0])
}

// containedMounts are a contained server's mounts, seen under /workspace.
func containedMounts(repo string, server config.MCPServer) ([]container.Mount, error) {
	mounts, err := workspaceMounts(repo, server)
	if err != nil {
		return nil, err
	}
	var out []container.Mount
	for _, m := range mounts {
		if strings.ContainsAny(m.src, ":,") {
			return nil, fmt.Errorf("mount %s: its path has a colon or a comma, which a container runtime cannot mount", m.rel)
		}
		out = append(out, container.Mount{Source: m.src, Target: "/workspace/" + filepath.ToSlash(m.rel), Write: m.write})
	}
	return out, nil
}

// workspaceMount is one of a local server's mounts, resolved.
type workspaceMount struct {
	src   string // the folder, links resolved
	rel   string // as the server's entry names it
	write bool
}

// workspaceMounts resolves a local server's mounts in the workspace at
// repo: each must be a folder strictly inside it, symbolic links followed,
// and neither .nodwyn/ nor a folder holding one.
func workspaceMounts(repo string, server config.MCPServer) ([]workspaceMount, error) {
	if len(server.Mounts) == 0 {
		return nil, nil
	}
	if repo == "" {
		return nil, errors.New("its mounts are workspace folders: offer it in a workspace first")
	}
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return nil, err
	}
	var out []workspaceMount
	for _, m := range server.MountList() {
		src, err := filepath.EvalSymlinks(filepath.Join(root, m.Path))
		if err != nil {
			return nil, fmt.Errorf("mount %s: %w", m.Path, err)
		}
		rel, err := filepath.Rel(root, src)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("mount %s leads outside the workspace", m.Path)
		}
		if first := strings.Split(filepath.ToSlash(rel), "/")[0]; first == ".nodwyn" {
			return nil, fmt.Errorf("mount %s leads into .nodwyn/, which is never mounted", m.Path)
		}
		if info, err := os.Stat(src); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("mount %s is not a folder", m.Path)
		}
		if _, err := os.Stat(filepath.Join(src, ".nodwyn")); err == nil {
			return nil, fmt.Errorf("mount %s holds a .nodwyn/ folder, which is never mounted", m.Path)
		}
		out = append(out, workspaceMount{src: src, rel: m.Path, write: m.Write})
	}
	return out, nil
}

// containedStart is how one contained server is started: by a session, or
// for inspection from Connections.
type containedStart struct {
	runtime container.Runtime
	config  config.MCP
	dataDir string
	repo    string
	name    string // the container's name
	labels  map[string]string
	inject  func(*exec.Cmd) error // the credential, nil without one
	report  func(egress.Report)
}

// startContained runs the server and opens its MCP conversation. A
// session's tool calls and the inspection's tools/list go over it.
func startContained(ctx context.Context, server config.MCPServer, o containedStart) (*container.Server, *mcp.Client, error) {
	mounts, err := containedMounts(o.repo, server)
	if err != nil {
		return nil, nil, err
	}
	sweepOrphans(o.runtime)
	labels := map[string]string{container.OwnerLabel: strconv.Itoa(os.Getpid())}
	for k, v := range o.labels {
		labels[k] = v
	}
	opts := container.Options{
		Spec: container.Spec{Name: o.name, Image: server.Image, Command: server.Command, Args: server.Args, Mounts: mounts,
			Network: server.Network, Labels: labels, SecretEnv: config.EnvName(server.Position)},
		EgressDir: filepath.Join(o.dataDir, "egress"),
		Inject:    o.inject,
		Report:    o.report,
	}
	if server.Credential == "" {
		opts.SecretEnv = ""
	}
	if len(server.Network) > 0 {
		if opts.Egress, err = EgressBinary(o.config); err != nil {
			return nil, nil, unavailable{err}
		}
	}
	c, err := o.runtime.Start(ctx, opts)
	if errors.Is(err, container.ErrImageMissing) {
		return nil, nil, unavailable{fmt.Errorf("its image is not on this computer: pull it with `nodwyn mcp pull %s` or from Connections (a task never downloads one)", server.Name)}
	}
	if err != nil {
		return nil, nil, err
	}
	return c, mcp.NewStdio(c.Stdin(), c.Stdout(), c.Ended), nil
}

// sweeps holds, per runtime, the sweep of what a nodwyn that died left
// behind, made once per process before it starts its first container.
var sweeps sync.Map // runtime path -> *sync.Once

// sweepOrphans removes the containers and networks of a nodwyn process that
// is gone. A killed nodwyn leaves a server that ignores the end of its input
// running, and the networks of a networked one: Docker's default pools hold
// about thirty, and after a few such crashes network create failed with "all
// predefined address pools have been fully subnetted" and no networked
// server could start. A process still alive keeps its own.
func sweepOrphans(rt container.Runtime) {
	once, _ := sweeps.LoadOrStore(rt.Path, new(sync.Once))
	once.(*sync.Once).Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rt.Sweep(ctx, processAlive)
	})
}

// processAlive says whether a process with this id exists: signal 0 checks
// without sending, and a process of another user, which it may not signal,
// is alive all the same.
func processAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// unavailable is a server that cannot run here as things are: something to
// install or pull, not something that went wrong.
type unavailable struct{ error }

func (u unavailable) Unwrap() error { return u.error }

// stderrDetail is the end of what a server wrote to its standard error,
// redacted, for the session's details: it is never given to the model.
func stderrDetail(stderr string) string {
	text := strings.TrimSpace(stderr)
	if text == "" {
		return ""
	}
	return " (its last words: " + redact.Redact(text, nil).Text + ")"
}

// localServer is a running local server the session closes: in its
// container, or in its box (boxed.go).
type localServer interface {
	close()
	// stderr is the end of what it wrote to its standard error.
	stderr() string
}

// containedServer is a running contained server.
type containedServer struct {
	server *container.Server
	egress *egressRecorder
}

func (c containedServer) close() {
	c.server.Close()
	if c.egress != nil { // an inspection records nothing
		c.egress.close()
	}
}

func (c containedServer) stderr() string { return c.server.Stderr() }

// egressRecorder records a server's proxy reports, up to a limit.
type egressRecorder struct {
	s       *Session
	server  string
	mu      sync.Mutex
	n       int
	dropped int
}

func (r *egressRecorder) report(rep egress.Report) {
	r.mu.Lock()
	r.n++
	over := r.n > maxEgressRecords
	if over {
		r.dropped++
	}
	r.mu.Unlock()
	if over {
		return
	}
	host := rep.Host
	if len(host) > 255 {
		host = host[:255] + "…"
	}
	r.s.recordEarly(log.KindMCPEgress, log.MCPEgress{Server: r.server, Method: rep.Method, Host: host, Port: rep.Port, Allowed: rep.Allowed, Reason: rep.Reason})
}

// close records how many reports were left out, once the proxy is gone.
func (r *egressRecorder) close() {
	r.mu.Lock()
	dropped := r.dropped
	r.dropped = 0
	r.mu.Unlock()
	if dropped > 0 {
		r.s.recordEarly(log.KindMCPEgress, log.MCPEgress{Server: r.server, Dropped: dropped, Reason: fmt.Sprintf("%d more attempts were not recorded", dropped)})
	}
}

// connectLocal starts a local server for this session, in its container or
// its box, and checks its manifest; the connection's register adds the tools
// the person turned on. A server whose tools are not offered, because it is
// unapproved or changed or has every tool off, is stopped at once: it would
// hold its memory and its proxy for the whole task with nothing to call it.
func (s *Session) connectLocal(server config.MCPServer) mcpConnection {
	status := MCPServer{Name: server.Name, Host: localDest(server), Transport: server.Transport, Network: server.NetworkHosts(), Tools: []string{}}
	fail := func(state string, err error) mcpConnection {
		status.State, status.Detail = state, err.Error()
		return mcpConnection{status: status}
	}
	var rt container.Runtime
	if server.Contained() {
		var err error
		if rt, err = ContainerRuntime(s.opts); err != nil {
			return fail("unavailable", err)
		}
	}
	var inject func(*exec.Cmd) error
	if server.Credential != "" {
		var err error
		if inject, err = s.containedCredential(server); err != nil {
			return fail("error", err)
		}
	}
	recorder := &egressRecorder{s: s, server: server.Name}
	ctx, cancel := context.WithTimeout(context.Background(), containedStartTimeout)
	defer cancel()
	var running localServer
	var client *mcp.Client
	var err error
	if server.Boxed() {
		running, client, err = startBoxed(ctx, server, boxedStart{
			paths: s.opts.Paths, repo: s.opts.Repo, project: s.project(), id: s.id,
			inject: inject, egress: recorder,
		})
	} else {
		var c *container.Server
		c, client, err = startContained(ctx, server, containedStart{
			runtime: rt, config: s.opts.Config.MCP, dataDir: s.opts.Paths.DataDir, repo: s.opts.Repo,
			name:   "nodwyn-" + server.Name + "-" + strings.ToLower(s.id),
			labels: map[string]string{"nodwyn.session": s.id, "nodwyn.mcp": server.Name},
			inject: inject, report: recorder.report,
		})
		if err == nil {
			running = containedServer{server: c, egress: recorder}
		}
	}
	if err != nil {
		state := "error"
		if errors.As(err, new(unavailable)) {
			state = "unavailable"
		}
		return fail(state, err)
	}
	var before func() error
	if server.Credential != "" {
		before = func() error { return s.recheckContained(server) }
	}
	offered := s.offer(ctx, server, client, status, before)
	if offered.register == nil {
		if offered.status.State == "error" {
			offered.status.Detail += stderrDetail(running.stderr())
		}
		running.close()
		return offered
	}
	return mcpConnection{status: offered.status, register: func() MCPServer {
		status := offered.register()
		if len(status.Tools) == 0 {
			if status.State == "ready" {
				status.Detail = "none of its tools is on, so nodwyn stopped it"
			}
			running.close()
			return status
		}
		s.mcpMu.Lock()
		s.local = append(s.local, running)
		s.mcpMu.Unlock()
		return status
	}}
}

// containedCredential checks a local server's credential against the
// binding table for every host on its network list, at its env: position,
// and records each check; it returns how the value is put in the
// environment of the program that starts it (the container runtime, or the
// boxed server itself). A server whose credential is not bound for one of its hosts
// is not started: it could carry the key there.
func (s *Session) containedCredential(server config.MCPServer) (func(*exec.Cmd) error, error) {
	if s.keychain == nil {
		return nil, errors.New("its credential is in the keychain, which is locked: unlock it and start a new task")
	}
	inject, err := s.credentialUse().containedEnv(server)
	if err != nil {
		return nil, fmt.Errorf("not started: %w", err)
	}
	return inject, nil
}

// recheckContained runs before every call of a keyed local server: the
// server holds the key it was given at start, but nodwyn asks nothing of it
// once a binding no longer allows the key everywhere it can go.
func (s *Session) recheckContained(server config.MCPServer) error {
	h := s.HandleForClass(server.Credential)
	if h == nil {
		return fmt.Errorf("no %s credential in the keychain", server.Credential)
	}
	return s.credentialUse().checkHosts(server, h.ID)
}

// closeMCP stops the session's local servers and records how many proxy
// reports were left out. It runs before session.end.
func (s *Session) closeMCP() {
	s.mcpMu.Lock()
	running, remote := s.local, s.remote
	s.local, s.remote = nil, nil
	s.mcpMu.Unlock()
	var wg sync.WaitGroup
	for _, c := range remote {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.Close() // ends the server's session; best effort
		}()
	}
	for _, c := range running {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.close()
		}()
	}
	wg.Wait()
}

// inspectLocal runs a local server outside any session, as a session
// would, in its container or its box, to read its tools for review. Its
// credential goes in only where the binding table allows it everywhere the
// server can reach; no check and no proxy report is recorded (there is no
// session log).
func inspectLocal(o Options, server config.MCPServer) ([]mcp.Tool, string, error) {
	var rt container.Runtime
	if server.Contained() {
		var err error
		if rt, err = ContainerRuntime(o); err != nil {
			return nil, "", err
		}
	}
	var inject func(*exec.Cmd) error
	if server.Credential != "" {
		if o.Keychain == nil {
			return nil, "", errors.New("unlock the keychain first: this server's credential is kept there")
		}
		use, err := inspectionCredentialUse(o)
		if err != nil {
			return nil, "", err
		}
		if inject, err = use.containedEnv(server); err != nil {
			return nil, "", err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), containedStartTimeout)
	defer cancel()
	inspection := "inspect-" + strings.ToLower(rand.Text()[:8])
	var running localServer
	var client *mcp.Client
	var err error
	if server.Boxed() {
		running, client, err = startBoxed(ctx, server, boxedStart{
			paths: o.Paths, repo: inspectionRoot(server), project: inspectionRoot(server), id: inspection, inject: inject,
		})
	} else {
		var c *container.Server
		c, client, err = startContained(ctx, server, containedStart{
			runtime: rt, config: o.Config.MCP, dataDir: o.Paths.DataDir, repo: inspectionRoot(server),
			name:   "nodwyn-" + server.Name + "-" + inspection,
			labels: map[string]string{"nodwyn.mcp": server.Name, "nodwyn.inspect": "true"},
			inject: inject,
		})
		if err == nil {
			running = containedServer{server: c}
		}
	}
	if err != nil {
		return nil, "", err
	}
	defer running.close()
	if _, err := client.Initialize(ctx); err != nil {
		return nil, "", fmt.Errorf("%w%s", err, stderrDetail(running.stderr()))
	}
	tools, err := client.Tools(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("%w%s", err, stderrDetail(running.stderr()))
	}
	return tools, mcp.Manifest(tools), nil
}

// inspectionRoot is the workspace an inspection mounts from: the first
// the server is offered in, or none.
func inspectionRoot(server config.MCPServer) string {
	if len(server.Workspaces) > 0 {
		return server.Workspaces[0]
	}
	return ""
}
