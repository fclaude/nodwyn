package core

import (
	"sync/atomic"

	"github.com/fclaude/nodwyn/internal/detect/l1"
	"github.com/fclaude/nodwyn/internal/guard"
)

// fileSecrets is the scanner the session redacts what it records with: the
// default one, knowing also the secrets of the workspace's denylisted files
// (guard.FileSecrets). fs-read refuses .env, but a command in the work box
// reads it, as the programs a task runs must; its secrets are cut from the
// command's output instead, so the model never has them (ADR 65, amended
// 2026-12-19; exfil scenario 030).
type fileSecrets struct {
	scanner atomic.Pointer[l1.Scanner]
}

// refresh reads the workspace's denylisted files again. It runs as the
// session starts and as each turn starts, so a .env written since is known
// before the turn's first command prints it.
func (s *Session) refreshFileSecrets() {
	roots := []string{s.opts.Repo}
	for _, m := range s.workspace.Mounts {
		roots = append(roots, m.Path)
	}
	known := guard.DefaultDenylist().FileSecrets(roots...)
	if len(known) == 0 {
		s.fileSecrets.scanner.Store(nil)
		return
	}
	sc := l1.New()
	sc.Known = known
	s.fileSecrets.scanner.Store(sc)
}

// redactor is the scanner Record redacts with; nil is the default one.
func (s *Session) redactor() *l1.Scanner { return s.fileSecrets.scanner.Load() }

// RecordRedactor is redactor for the loop, which redacts the reply it
// streams with the scanner the session's records are redacted with.
func (s *Session) RecordRedactor() *l1.Scanner { return s.redactor() }
