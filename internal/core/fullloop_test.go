package core

import (
	"os"
	"path/filepath"
	"testing"
)

// fullLoop turns back on, for a test, the switches the loop still has from
// before the lean ladder: the interactive prompt with every tool, the plan
// shown, the reading reminder and the environment hint (ADR 32, amended
// 2026-10-17). There is one default loop since 2026-12-19 (amended), and a
// project turns these on in its init.scm as these lines do; the switches
// that tied on the benchmark are gone (amended 2026-12-20). Most of this package's tests
// were written against that loop and pin its turns, so the rigs load it, as
// a project would; the tests of the default loop itself (profile_test.go)
// build their sessions without it.
const fullLoop = `(define lean-prompt #f)
(define lean-plan-hidden #f)
(define lean-no-read-reminder #f)
(define lean-no-envhint #f)
`

// fullLoopInit is an init file outside the session's folder holding
// fullLoop, for Options.InitFile, which is the embedder's authority and needs
// no trust.
func fullLoopInit(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "init.scm")
	if err := os.WriteFile(path, []byte(fullLoop), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
