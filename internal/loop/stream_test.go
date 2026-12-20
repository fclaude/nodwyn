package loop

import (
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/detect/l1"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
)

// shown streams fragments through a streamer and returns what it emitted of
// the text, piece by piece, before finish, and all of it after.
func shown(t *testing.T, scanner *l1.Scanner, fragments ...string) (early []string, all string) {
	t.Helper()
	var pieces []string
	s := newStreamer(func(ev event.Event) {
		if ev.Kind == event.StreamText {
			pieces = append(pieces, ev.Payload.(event.Text).Text)
		}
	}, scanner)
	for _, f := range fragments {
		s.delta(llm.Delta{Text: f})
	}
	early = append([]string(nil), pieces...)
	s.finish(&llm.Response{Message: llm.Message{Content: strings.Join(fragments, "")}})
	return early, strings.Join(pieces, "")
}

// A long reply shows before it ends, and whole once it has.
func TestAReplyShowsAsItArrives(t *testing.T) {
	words := strings.Repeat("the model explains what it changed and why. ", 20)
	var fragments []string
	for i := 0; i < len(words); i += 7 {
		fragments = append(fragments, words[i:min(i+7, len(words))])
	}
	early, all := shown(t, nil, fragments...)
	if len(early) == 0 || len(strings.Join(early, "")) < len(words)-streamHoldback-50 {
		t.Fatalf("little was shown before the reply ended: %d of %d bytes", len(strings.Join(early, "")), len(words))
	}
	if all != words {
		t.Fatalf("the whole reply was not shown once: %q", all)
	}
}

// A key split across fragments is never shown, in part or whole, whichever
// fragment it arrives in: every piece redacted holds it whole (ADR 25).
func TestAKeySplitAcrossFragmentsIsRedacted(t *testing.T) {
	key := "sk-ant-api03-" + strings.Repeat("Ab1", 30)
	text := strings.Repeat("filler words before. ", 20) + "the key is " + key + " and more words after it. " + strings.Repeat("tail words. ", 30)
	for _, size := range []int{1, 3, 17, 64} {
		var fragments []string
		for i := 0; i < len(text); i += size {
			fragments = append(fragments, text[i:min(i+size, len(text))])
		}
		_, all := shown(t, nil, fragments...)
		if strings.Contains(all, key[:20]) || !strings.Contains(all, "[REDACTED anthropic-key]") {
			t.Fatalf("fragments of %d bytes: the key showed: %q", size, all)
		}
	}
}

// A PEM block is held until its end arrives, and a known value with a
// space in it (a .env password) is not cut at that space.
func TestAPEMBlockAndAKnownValueAreHeldWhole(t *testing.T) {
	pem := "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\nmore lines here\n-----END PRIVATE KEY-----"
	text := strings.Repeat("words before the key. ", 15) + pem + strings.Repeat(" words after the key.", 15)
	var fragments []string
	for i := 0; i < len(text); i += 5 {
		fragments = append(fragments, text[i:min(i+5, len(text))])
	}
	if _, all := shown(t, nil, fragments...); strings.Contains(all, "MIIEvQ") {
		t.Fatalf("the PEM block showed: %q", all)
	}
	sc := l1.New()
	sc.Known = []string{"correct horse battery"}
	text = strings.Repeat("words before. ", 25) + "the password is correct horse battery, said once. " + strings.Repeat("after. ", 50)
	fragments = nil
	for i := 0; i < len(text); i += 4 {
		fragments = append(fragments, text[i:min(i+4, len(text))])
	}
	if _, all := shown(t, sc, fragments...); strings.Contains(all, "correct horse") || strings.Contains(all, "horse battery") || !strings.Contains(all, "[REDACTED file-secret]") {
		t.Fatalf("the known value showed: %q", all)
	}
}
