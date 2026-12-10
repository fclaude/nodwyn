package guard

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// A write refused for a path outside the repository and the scratch
// directory says where a throwaway file goes, as the prompts write it: on
// the long-context benchmark 68 writes were refused so in 56 of nodwyn's
// 107 attempts, though the prompts name $TMPDIR (ADR 17, amended
// 2026-10-10).
func TestRepoPinRefusalNamesTheScratchDirectory(t *testing.T) {
	repo, scratch, outside := t.TempDir(), t.TempDir(), t.TempDir()
	pin := RepoPin{Root: repo, Scratch: scratch}
	d := pin.Check(context.Background(), writePrim, writeArgs(filepath.Join(outside, "check.sh")))
	if d.Verdict != Deny || !strings.Contains(d.Reason, "a throwaway file goes in the scratch directory, written as $TMPDIR/check.sh") {
		t.Fatalf("refusal: %+v", d)
	}
}
