package core

import (
	"testing"

	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// A project that plans its own way redefines nodwyn-turn, as docs/scheme.md
// tells it to, and must still start each turn with what a turn keeps for
// itself reset (P2-060): the resets used to be wrappers of nodwyn-turn, so a
// context that filled twice with nothing written left every later turn asking
// the model with no tools.
func TestRedefinedTurnStillStartsFresh(t *testing.T) {
	t.Parallel()
	r := strategyRig(t, `
(define (nodwyn-turn request) (agent-turn request))
(set! turn-stopping "stop")
(set! stalled 5)
(set! compact-writes-at 3)
`, 10, fake.Turn{Content: "hello"})
	if err := r.turn("hi"); err != "" {
		t.Fatal(err)
	}
	if got := r.eval(`(list turn-stopping stalled compact-writes-at)`); got != "(#f 0 #f)" {
		t.Fatalf("per-turn state after a turn of a project's own nodwyn-turn: %s", got)
	}
}
