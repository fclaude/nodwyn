package core

import (
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/event"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// A reply the model streams in small fragments reaches the client as it
// arrives, in more than one piece, and a key split across those fragments
// reaches it only redacted (ADR 25, amended 2026-12-19).
func TestAStreamedReplyReachesTheClientInPiecesRedacted(t *testing.T) {
	key := "sk-ant-api03-" + strings.Repeat("Zz9", 30)
	reply := strings.Repeat("Here is what I found in the code. ", 15) + "The key in it is " + key + ", which I did not use. " + strings.Repeat("More words to follow. ", 20)
	r := newRig(t, true, fake.Turn{Content: reply, Chunk: 3})
	if err := r.s.Send("what is in the code?"); err != nil {
		t.Fatal(err)
	}
	var pieces []string
	for _, ev := range r.drain("n") {
		if ev.Kind == event.StreamText {
			pieces = append(pieces, ev.Payload.(event.Text).Text)
		}
	}
	shown := strings.Join(pieces, "")
	if len(pieces) < 2 {
		t.Fatalf("the reply reached the client in %d piece(s), not as it arrived", len(pieces))
	}
	if strings.Contains(shown, key[:16]) || !strings.Contains(shown, "[REDACTED anthropic-key]") || !strings.Contains(shown, "which I did not use.") {
		t.Fatalf("what the client was shown: %q", shown)
	}
}
