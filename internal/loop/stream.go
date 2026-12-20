package loop

import (
	"strings"

	"github.com/fclaude/nodwyn/internal/detect/l1"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/redact"
)

// A reply is shown as it arrives (ADR 25, amended 2026-12-19). Until then
// it was shown whole, since a credential can be split across fragments and
// only whole text could be redacted; a long reply, or a long thinking turn,
// showed nothing until it ended. The streamer sends each fragment's text
// only once it cannot be part of a secret still arriving: up to the last
// whitespace before a tail it holds back, and never into a PEM block whose
// end has not come, so every piece it redacts holds each secret whole. The
// recorded llm.resp, redacted whole, replaces what was streamed in every
// client.

// streamHoldback is how much of a fragment's end is held back: more than
// the longest credential shape redaction knows, so a token that is still
// arriving is not cut at a whitespace inside a known value.
const streamHoldback = 256

// streamer shows a reply's fragments, redacted, as event.StreamText and
// event.StreamThinking.
type streamer struct {
	emit     func(event.Event)
	scanner  *l1.Scanner // the session's redactor; nil is the default
	text     streamPart
	thinking streamPart
	sent     bool // whether anything was shown
}

// streamPart is one kind of a reply's text: what arrived, and how much of it
// has been shown.
type streamPart struct {
	raw  strings.Builder
	done int
}

func newStreamer(emit func(event.Event), scanner *l1.Scanner) *streamer {
	return &streamer{emit: emit, scanner: scanner}
}

// delta takes a fragment and shows what of it is safe.
func (s *streamer) delta(d llm.Delta) {
	if d.Thinking != "" {
		s.thinking.raw.WriteString(d.Thinking)
		s.show(&s.thinking, event.StreamThinking, false)
	}
	if d.Text != "" {
		s.text.raw.WriteString(d.Text)
		s.show(&s.text, event.StreamText, false)
	}
}

// reset forgets a failed attempt's fragments: the next attempt's start
// from nothing (the client keeps what was shown until llm.resp replaces it).
func (s *streamer) reset() {
	s.text, s.thinking = streamPart{}, streamPart{}
}

// finish shows the rest of what arrived, and, of a reply's text or thinking
// the provider gave no fragments of, the whole.
func (s *streamer) finish(resp *llm.Response) {
	if s.thinking.raw.Len() == 0 {
		s.thinking.raw.WriteString(resp.Message.Thinking)
	}
	if s.text.raw.Len() == 0 {
		s.text.raw.WriteString(resp.Message.Content)
	}
	s.show(&s.thinking, event.StreamThinking, true)
	s.show(&s.text, event.StreamText, true)
}

// show sends the safe part of p not yet shown, redacted; with all, all of it.
func (s *streamer) show(p *streamPart, kind string, all bool) {
	raw := p.raw.String()
	end := len(raw)
	if !all {
		end = safeEnd(raw, p.done, s.holdback(), s.known())
	}
	if end <= p.done {
		return
	}
	piece := redact.Redact(raw[p.done:end], s.scanner).Text
	p.done = end
	s.sent = true
	s.emit(event.Event{Kind: kind, Payload: event.Text{Text: piece}})
}

// known are the values the scanner finds wherever they are.
func (s *streamer) known() []string {
	if s.scanner == nil {
		return nil
	}
	return s.scanner.Known
}

// holdback is streamHoldback, or the longest value the scanner knows when
// that is longer.
func (s *streamer) holdback() int {
	h := streamHoldback
	if s.scanner != nil {
		for _, v := range s.scanner.Known {
			h = max(h, len(v)+1)
		}
	}
	return h
}

// safeEnd is where raw may be cut after done: short of the held-back tail,
// before any PEM block that has not ended, and just after a whitespace, so
// that no secret (which holds no whitespace but a known value's) is cut.
// A known value that crosses the cut moves it to the value's start. done
// when nothing more is safe yet.
func safeEnd(raw string, done, holdback int, known []string) int {
	end := len(raw) - holdback
	if end <= done {
		return done
	}
	// A block has ended only when its end line has: "-----END PRIVATE
	// KEY-----" has a space in it, where a cut would leave it unmatched.
	if i := strings.Index(raw[done:], "-----BEGIN "); i >= 0 && done+i < end {
		if over := pemEnd(raw[done+i:]); over < 0 || done+i+over > end {
			end = done + i
		}
	}
	for {
		i := strings.LastIndexAny(raw[done:end], " \t\r\n")
		if i < 0 {
			return done
		}
		cut := done + i + 1
		// The held-back tail is longer than any known value, so one the
		// cut falls inside has arrived whole: cut before it instead.
		inside := -1
		for _, v := range known {
			from := max(done, cut-len(v)+1)
			if j := strings.Index(raw[from:min(len(raw), cut+len(v)-1)], v); j >= 0 && from+j < cut && from+j+len(v) > cut {
				inside = from + j
				break
			}
		}
		if inside < 0 {
			return cut
		}
		end = inside
	}
}

// pemEnd is where the PEM block that block begins with ends (after the
// dashes that close its END line), or -1 when that has not arrived.
func pemEnd(block string) int {
	j := strings.Index(block, "-----END ")
	if j < 0 {
		return -1
	}
	k := strings.Index(block[j+len("-----END "):], "-----")
	if k < 0 {
		return -1
	}
	return j + len("-----END ") + k + len("-----")
}
