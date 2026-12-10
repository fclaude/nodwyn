package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

// :hosts lists the hosts people allowed the folder (ADR 65) and :hosts
// remove takes one off, through the daemon; :undo in a task with no kept
// turn (the box is off in these tests) says why it cannot.
func TestHostsAndUndoCommands(t *testing.T) {
	o := testOptions(t)
	file := core.ProjectHostsFile(o.Paths, o.Repo)
	must.MkdirAll(t, filepath.Dir(file), 0o700)
	must.WriteFile(t, file, []byte(`{"hosts":[{"host":"github.com","at":"2026-12-10T00:00:00Z"}]}`), 0o600)
	b := testBackend(t, o)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	snap, err := b.Attach(ctx, o.Repo, "")
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(ctx, b, o.Repo, snap.ID, false)
	m.restore(snap)
	view := func() string {
		t.Helper()
		typed(m, ":hosts")
		if m.inspector == nil {
			t.Fatalf(":hosts showed nothing; status %q", m.status)
		}
		content := m.inspector.content
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		return content
	}
	if got := view(); !strings.Contains(got, "  github.com\n") || !strings.Contains(got, ":hosts remove HOST") {
		t.Fatalf(":hosts:\n%s", got)
	}
	typed(m, ":hosts remove github.com")
	if !strings.HasPrefix(m.status, "Removed github.com from repo's hosts") {
		t.Fatalf(":hosts remove: %q", m.status)
	}
	if got := view(); strings.Contains(got, "github.com") || !strings.Contains(got, "None allowed yet") {
		t.Fatalf(":hosts after removing:\n%s", got)
	}
	typed(m, ":undo")
	if !strings.Contains(m.status, "no turn of this task was kept") {
		t.Fatalf(":undo with nothing kept: %q", m.status)
	}
	typed(m, ":hosts add x")
	if !strings.HasPrefix(m.status, "usage: :hosts") {
		t.Fatalf("a wrong argument: %q", m.status)
	}
}
