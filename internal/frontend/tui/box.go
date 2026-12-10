package tui

// The work box's commands (ADR 65): :hosts lists the hosts a project's
// commands reach without asking and :hosts remove takes one off, as the
// console's Workspaces page does; :undo puts the workspace back as it was
// before the task's latest turn, as the console's Undo this turn does.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fclaude/nodwyn/internal/log"
)

// ProjectHosts lists the hosts people allowed the project (hosts.project.list).
func (r *remote) ProjectHosts(ctx context.Context, project string) ([]string, error) {
	var hosts []string
	err := r.client.Call(ctx, "hosts.project.list", map[string]any{"repo": project}, &hosts)
	return hosts, err
}

// RemoveProjectHost takes one off (hosts.project.remove).
func (r *remote) RemoveProjectHost(ctx context.Context, project, host string) error {
	return r.client.Call(ctx, "hosts.project.remove", map[string]any{"repo": project, "host": host}, nil)
}

// UndoTurn puts the task's workspace back as it was before a turn
// (session.undo_turn); the note saying what changed arrives in the
// transcript.
func (r *remote) UndoTurn(ctx context.Context, id string, turn uint64) error {
	return r.client.Call(ctx, "session.undo_turn", map[string]any{"id": id, "turn": turn}, nil)
}

// formatHosts is the :hosts view.
func formatHosts(project string, hosts []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Hosts %s's commands reach without asking (ADR 65)\n\n", project)
	if len(hosts) == 0 {
		b.WriteString("None allowed yet: its commands reach the package registries and config.toml's [box] hosts, and a new host asks.\n")
	}
	for _, h := range hosts {
		b.WriteString("  " + h + "\n")
	}
	b.WriteString("\n:hosts remove HOST takes one off: a task opened later asks before reaching it.\n")
	return b.String()
}

// boxCommand runs :hosts remove HOST and :undo.
func (m *model) boxCommand(fields []string) tea.Cmd {
	b, id, project := m.backend, m.id, m.project
	if project == "" {
		project = m.repo
	}
	var done string
	var work func(context.Context) error
	switch {
	case len(fields) == 3 && fields[0] == ":hosts" && fields[1] == "remove":
		host := fields[2]
		done = "Removed " + host + " from " + filepath.Base(project) + "'s hosts: a task opened later asks before reaching it."
		work = func(ctx context.Context) error { return b.RemoveProjectHost(ctx, project, host) }
	case len(fields) == 1 && fields[0] == ":undo":
		done = "Putting the folder back as it was before the latest turn; the transcript says what changed."
		work = func(ctx context.Context) error {
			events, err := b.History(ctx, id)
			if err != nil {
				return err
			}
			var turn uint64
			for _, ev := range events {
				var snap log.TurnSnapshot
				if ev.Kind == log.KindTurnSnapshot && ev.Decode(&snap) == nil {
					turn = snap.Turn
				}
			}
			if turn == 0 {
				return fmt.Errorf("no turn of this task was kept: turns are kept in a git work tree with the work box on")
			}
			return b.UndoTurn(ctx, id, turn)
		}
	default:
		m.status = "usage: :hosts lists the project's hosts, :hosts remove HOST takes one off; :undo puts the folder back as it was before the latest turn"
		return nil
	}
	m.composer.Reset()
	m.operations++
	m.working = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
		defer cancel()
		return actionResult{kind: "box", err: work(ctx), done: done}
	}
}
