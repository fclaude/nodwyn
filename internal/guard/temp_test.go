package guard_test

import (
	"context"
	"strings"
	"testing"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/guard"
)

// The repository pin lets a file tool use /tmp in the same session, and its
// refusal of anything else outside says nothing was done.
func TestTheRepoPinAllowsTmpWhenItIsGiven(t *testing.T) {
	temp := guard.TempDir()
	if temp == "" {
		t.Skip("no /tmp")
	}
	repo := t.TempDir()
	pin := guard.RepoPin{Root: repo, Temp: temp}
	if pin.Resolve("/tmp/repro.py") == "" {
		t.Error("/tmp/repro.py is not inside")
	}
	if pin.Resolve("/tmp/id_rsa") != "" || pin.Resolve("/etc/hosts") != "" || pin.Resolve("/tmp/../etc/hosts") != "" {
		t.Error("a credential's name, or a path outside /tmp, is inside")
	}
	ctx := scheme.WithOrigin(context.Background(), scheme.OriginModel)
	if d := pin.Check(ctx, writeP(), []scheme.Value{scheme.Str("/tmp/repro.py"), scheme.Str("x")}); d.Verdict != guard.Allow {
		t.Errorf("a write to /tmp: %+v", d)
	}
	if d := pin.Check(ctx, writeP(), []scheme.Value{scheme.Str("/etc/x"), scheme.Str("x")}); d.Verdict != guard.Deny || !strings.Contains(d.Reason, "outside the repository, $TMPDIR and /tmp, so the call was refused and nothing was done") {
		t.Errorf("a write outside: %+v", d)
	}
	if (guard.RepoPin{Root: repo}).Resolve("/tmp/repro.py") != "" {
		t.Error("without Temp, /tmp is inside")
	}
}
