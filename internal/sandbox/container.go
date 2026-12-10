package sandbox

// The container backend (ADR 65, amended 2026-12-10): the box is a container
// of an image the person chose, for a server or a clone not trusted with
// the host's toolchain. Its hosts are fixed when it starts (the proxy
// container of ADR 23 cannot ask about a new one), the browser cannot reach
// its servers, and a program a command left running stays until the box
// is removed with the session: the runtime's exec does not end what it
// started when it is killed.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/container"
	"github.com/fclaude/nodwyn/internal/egress"
)

// ContainerOptions make the box a container.
type ContainerOptions struct {
	Runtime container.Runtime
	Image   string // name@sha256:…, already on the computer
	// Hosts are what the box reaches, through the proxy container: fixed
	// when the box starts. Empty, it has no network.
	Hosts             []string
	Egress, EgressDir string
	Report            func(egress.Report)
}

type containerBox struct {
	b   *Box
	box *container.Box
}

func openContainer(b *Box) (platform, string, error) {
	o := b.policy.Container
	var mounts []container.Mount
	add := func(path string, write bool) {
		mounts = append(mounts, container.Mount{Source: path, Target: path, Write: write})
	}
	for _, dir := range []string{b.policy.Work, b.policy.Tmp, b.policy.Cache} {
		add(dir, true)
	}
	for _, m := range b.policy.Mounts {
		add(m.Path, m.Write)
	}
	for _, dir := range b.gitDirs {
		if !strings.HasPrefix(dir, b.policy.Work+"/") {
			add(dir, true)
		}
	}
	for _, ro := range b.readOnly() {
		if exists(ro) {
			add(ro, false)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	box, err := o.Runtime.StartBox(ctx, container.BoxOptions{
		Name: "nodwyn-box-" + b.policy.ID, Image: o.Image, Mounts: mounts, Network: o.Hosts,
		Env:    append([]string{"TMPDIR=" + b.policy.Tmp, MarkerEnv + "=" + b.policy.ID}, b.cacheEnv()...),
		Labels: map[string]string{"nodwyn.box": b.policy.ID},
		Egress: o.Egress, EgressDir: o.EgressDir, Report: o.Report,
	})
	if errors.Is(err, container.ErrImageMissing) {
		return nil, "", fmt.Errorf("%w: the box's image %s is not on this computer: pull it with %s pull %s", ErrUnavailable, o.Image, o.Runtime.Kind, o.Image)
	}
	if err != nil {
		return nil, "", fmt.Errorf("%w: the box's container: %v", ErrUnavailable, err)
	}
	return &containerBox{b: b, box: box}, "container", nil
}

func (c *containerBox) command(cmd *exec.Cmd, name string, args []string) error {
	// The image's own PATH and home are the program's, not the host's.
	var env []string
	for _, kv := range cmd.Env {
		if !strings.HasPrefix(kv, "PATH=") && !strings.HasPrefix(kv, "HOME=") {
			env = append(env, kv)
		}
	}
	c.box.Command(cmd, append([]string{name}, args...), env)
	return nil
}

// env is empty: the container has the box's variables from its start.
func (c *containerBox) env() []string { return nil }

func (c *containerBox) tmuxDir() (string, string) { return "/tmp", "" }

func (c *containerBox) started(int) {}

func (c *containerBox) processes(ctx context.Context) ([]Process, error) {
	out, err := c.box.Run(ctx, "ps", "-eo", "pid=,ppid=,args=")
	if err != nil {
		return nil, fmt.Errorf("the box's image has no ps: %w", err)
	}
	var procs []Process
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		command := strings.Join(f[2:], " ")
		if pid == 1 || strings.HasPrefix(command, "ps -eo") {
			continue
		}
		procs = append(procs, Process{PID: pid, PPID: ppid, Command: cut(command)})
	}
	return procs, nil
}

func (c *containerBox) stop(ctx context.Context, pid int) error {
	if _, err := c.box.Run(ctx, "kill", "-TERM", strconv.Itoa(pid)); err != nil {
		return fmt.Errorf("no process %d in the work box", pid)
	}
	return nil
}

func (c *containerBox) dialLoopback(context.Context, int) (net.Conn, error) {
	return nil, errors.New("the task's browser does not reach the servers of a box that is a container")
}

func (c *containerBox) close() { c.box.Close() }
