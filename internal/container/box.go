package container

// The work box in a container (ADR 65, amended 2026-12-10): for a server, or
// a clone nodwyn's user does not trust with the host's toolchain, the box
// can be a container of an image the person chose, pinned by digest and
// already here, instead of the system's own sandbox. It runs a command of
// its image's that waits (sleep infinity) and each program is an exec in
// it; with hosts to reach it is on a network whose only way out is the
// egress proxy contained MCP servers use (ADR 23), which lets through those
// hosts alone.

import (
	"context"
	"os"
	"os/exec"
	"strconv"

	"github.com/fclaude/nodwyn/internal/egress"
)

// Limits a work box's container runs with: a build's, not a server's.
const (
	boxMemory = "8g"
	boxPids   = "4096"
)

// BoxOptions say how to run a work box.
type BoxOptions struct {
	Name   string
	Image  string // name@sha256:…, already on the computer
	Mounts []Mount
	// Network is what the egress proxy lets through (host, or host:port);
	// empty, the box has no network at all.
	Network []string
	// Env are variables every program in the box has.
	Env    []string
	Labels map[string]string
	// Egress and EgressDir are the proxy's binary and a private folder for
	// its copy; Report receives what it reports.
	Egress, EgressDir string
	Report            func(egress.Report)
}

// Box is a running work box container.
type Box struct {
	server *Server // the proxy, the networks and their removal
	name   string
	rt     Runtime
}

// StartBox runs a work box container, and first its proxy when it has
// hosts to reach. ctx bounds starting; the box runs until Close.
func (r Runtime) StartBox(ctx context.Context, o BoxOptions) (_ *Box, err error) {
	present, err := r.ImagePresent(ctx, o.Image)
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, ErrImageMissing
	}
	spec := Spec{Name: o.Name, Image: o.Image, Network: o.Network, Labels: o.Labels, Mounts: o.Mounts}
	s := &Server{rt: r, spec: spec, stderr: NewTail(stderrKept), exited: make(chan struct{})}
	b := &Box{server: s, name: o.Name, rt: r}
	defer func() {
		if err != nil {
			b.Close()
		}
	}()
	proxy := ""
	if spec.networked() {
		if proxy, err = s.startProxy(ctx, Options{Spec: spec, Egress: o.Egress, EgressDir: o.EgressDir, Report: o.Report}); err != nil {
			return nil, err
		}
	}
	if _, err := r.output(ctx, r.boxArgs(o, proxy)...); err != nil {
		return nil, err
	}
	return b, nil
}

// boxArgs is the box's run command: detached, removed when it stops, no
// capability and no privilege gained through setuid, the person's uid in
// it (so what it writes in the workspace is theirs), the mounts at the
// paths the host has them, and no network or the internal one.
func (r Runtime) boxArgs(o BoxOptions, proxy string) []string {
	args := []string{"run", "-d", "--rm", "--name=" + o.Name, "--pull=never", "--log-driver=none",
		"--cap-drop=ALL", "--security-opt=no-new-privileges", "--memory=" + boxMemory, "--pids-limit=" + boxPids,
		"--tmpfs=/tmp:rw,nosuid,nodev,size=1g"}
	args = append(args, Spec{Labels: o.Labels}.labels()...)
	if r.Kind == "podman" {
		args = append(args, "--http-proxy=false", "--userns=keep-id")
	} else {
		args = append(args, "--user="+strconv.Itoa(os.Getuid())+":"+strconv.Itoa(os.Getgid()))
	}
	if proxy != "" {
		args = append(args, "--network="+Spec{Name: o.Name}.internal())
		for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
			args = append(args, "--env="+name+"="+proxy)
		}
		args = append(args, "--env=NO_PROXY=localhost,127.0.0.1,::1", "--env=no_proxy=localhost,127.0.0.1,::1")
	} else {
		args = append(args, "--network=none")
	}
	for _, kv := range o.Env {
		args = append(args, "--env="+kv)
	}
	for _, m := range o.Mounts {
		mode := "ro"
		if m.Write {
			mode = "rw"
		}
		args = append(args, "--volume="+m.Source+":"+m.Target+":"+mode+",z")
	}
	return append(args, "--entrypoint=sleep", o.Image, "infinity")
}

// execScript runs the runtime's exec with a terminal when the client has
// one (term-open's), from the folder the client was started in.
const execScript = `if [ -t 0 ]; then t=-t; else t=; fi; exec "$0" exec -i $t -w "$PWD" "$@"`

// Command makes cmd run argv in the box with env: the runtime's exec, run
// through the host's sh, which passes -t when its standard input is a
// terminal and the caller's folder as the program's.
func (b *Box) Command(cmd *exec.Cmd, argv, env []string) {
	args := []string{"-c", execScript, b.rt.Path}
	for _, kv := range env {
		args = append(args, "--env="+kv)
	}
	args = append(args, b.name)
	args = append(args, argv...)
	cmd.Path = "/bin/sh"
	cmd.Args = append([]string{"sh"}, args...)
	cmd.Env = environ(runtimeEnv)
}

// Run runs argv in the box and returns its output.
func (b *Box) Run(ctx context.Context, argv ...string) (string, error) {
	return b.rt.output(ctx, append([]string{"exec", b.name}, argv...)...)
}

// Close removes the box, its proxy and its networks, and everything that
// ran in it.
func (b *Box) Close() {
	if b.server == nil {
		return
	}
	_ = b.server.Close()
}
