package prim

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/sandbox"
)

// shellPS builds (shell-ps): the processes in the session's work box (ADR
// 65). The system's ps cannot run in the box on macOS: it asks a system
// service that would show every process on the computer and its arguments,
// which the box refuses. This shows the box's alone, on both systems: what
// a background server, a watcher or a tmux session left running.
func shellPS(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "shell-ps",
		Meta: scheme.Meta{
			Doc:  "List the processes running in the session's work box, where every command runs: process id, parent's id and command line, one per line. The system's ps shows nothing of the box on macOS; use this instead. Stop one with shell-stop and its process id.",
			Host: true, TaintSource: scheme.TagShell,
		},
		Handler: func(c *scheme.Call) (scheme.Value, error) {
			procs, err := o.Box.Processes(c.Ctx)
			if err != nil {
				return scheme.Value{}, fmt.Errorf("shell-ps: %w", err)
			}
			return scheme.Str(psText(procs)), nil
		},
	}
}

// psText is the process list as the model reads it.
func psText(procs []sandbox.Process) string {
	if len(procs) == 0 {
		return "no process is running in the work box"
	}
	var b strings.Builder
	b.WriteString("PID PPID COMMAND\n")
	for _, p := range procs {
		fmt.Fprintf(&b, "%d %d %s\n", p.PID, p.PPID, p.Command)
	}
	return b.String()
}

// boxPID is a shell-stop id that names a process in the work box by its
// number, as shell-ps lists it.
func boxPID(o Options, id string) (int, bool) {
	if o.Box == nil || id == "" {
		return 0, false
	}
	n, err := strconv.Atoi(id)
	return n, err == nil && n > 0
}
