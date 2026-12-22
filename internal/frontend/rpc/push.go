package rpc

import (
	"context"
	"strings"

	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/frontend/run"
	"github.com/fclaude/nodwyn/internal/log"
)

// PushNotice is something the person is told on their other devices while
// nobody looks (ADR 52, amended 2026-12-21). It says what kind of thing
// happened and to which task: the words are the browser's own (sw.js), and
// fixed.
type PushNotice struct {
	Kind string // PushAnswer, PushFinished or PushKeys
	ID   string // the task's, "" for PushKeys
	// Open names the paired devices with a window in front of the person now:
	// it shows them what waits, so they are not told.
	Open map[string]bool
}

// The kinds of notice, which sw.js has the words for.
const (
	PushAnswer   = "answer"   // a task asks a question
	PushFinished = "finished" // a task's turn ended by itself
	PushKeys     = "keys"     // a locked keychain holds back a scheduled run
)

// showingParams is what a window shows: whether it is in front of the
// person at all, and the task on it, "" for another page.
type showingParams struct {
	ID      string `json:"id"`
	Visible bool   `json:"visible"`
}

// showing records what the caller's window shows (session.showing), until it
// says otherwise or disconnects. A console in a hidden tab, or on a phone
// that is locked, keeps its connection and its subscriptions for a while, so
// neither says that anybody is looking.
func (s *server) showing(req request, client *peer) (any, *rpcError) {
	var p showingParams
	if err := params(req.Params, &p, "id", "visible"); err != nil {
		return nil, err
	}
	s.watch.mu.Lock()
	defer s.watch.mu.Unlock()
	if s.watch.windows == nil {
		s.watch.windows = make(map[*peer]showingParams)
	}
	s.watch.windows[client] = p
	return struct{}{}, nil
}

// devices names the paired devices with a window in front of the person.
func (w *stateWatch) devices() map[string]bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	open := map[string]bool{}
	for client, window := range w.windows {
		if name, ok := strings.CutPrefix(client.via, "web:"); ok && window.Visible {
			open[name] = true
		}
	}
	return open
}

// shown reports whether a window shows the stream's task now. A client that
// never says what it shows (a terminal, the iPhone app) shows the task it
// subscribed to.
func (w *stateWatch) shown(stream *eventStream) bool {
	stream.mu.Lock()
	subscribers := make([]*peer, 0, len(stream.subscribers))
	for client := range stream.subscribers {
		subscribers = append(subscribers, client)
	}
	stream.mu.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, window := range w.windows {
		if window.Visible && window.ID == stream.session.ID() {
			return true
		}
	}
	for _, client := range subscribers {
		if _, says := w.windows[client]; !says {
			return true
		}
	}
	return false
}

// sendAway sends a notice without waiting for it: a push service may be slow
// or out of reach, and a session's events do not wait.
func (s *server) sendAway(notice PushNotice) {
	if s.push == nil {
		return
	}
	s.pushes.Go(func() { s.push(s.base(), notice) })
}

// awayNotices decides what one session's events are worth telling a person
// who is not looking. The session's drain goroutine alone uses it.
type awayNotices struct {
	s       *server
	session *core.Session
	driver  *run.Driver
	stream  *eventStream
	// asked are the questions already told of, or seen in a window, and
	// still waiting: each is told once.
	asked map[string]bool
	// worked says that the turn running is the conversation's: a policy
	// read, a restored file and an evaluation are turns too, which finish
	// under the eyes of whoever asked for them.
	worked bool
	// ended is how the last such turn ended, until it has been told of.
	ended *log.TurnEnd
}

// observe takes note of ev, before tell is asked what it is worth.
func (a *awayNotices) observe(ev event.Event) {
	switch ev.Kind {
	case string(log.KindUserMsg), string(log.KindScheduleRun):
		a.worked = true
	case string(log.KindTurnEnd):
		if end, ok := ev.Payload.(log.TurnEnd); ok && a.worked {
			a.ended = &end
		}
		a.worked = false
	}
}

// tell sends a notice for a question not told of yet, and for a turn that
// ended by itself with nothing following it, when no window shows the task.
func (a *awayNotices) tell() {
	if a.s.push == nil {
		return
	}
	pending, err := a.session.PendingPrompts()
	if err != nil {
		return
	}
	asked, fresh := map[string]bool{}, false
	for _, ev := range pending {
		id := promptID(ev)
		asked[id] = true
		fresh = fresh || !a.asked[id]
	}
	a.asked = asked
	if fresh {
		a.send(PushAnswer)
	}
	if a.ended == nil || len(pending) > 0 || a.session.Busy() || a.driver.Active() {
		return
	}
	if a.byItself() {
		a.send(PushFinished)
	}
	a.ended = nil
}

func (a *awayNotices) send(kind string) {
	if a.s.watch.shown(a.stream) {
		return
	}
	a.s.sendAway(PushNotice{Kind: kind, ID: a.session.ID(), Open: a.s.watch.devices()})
}

// byItself says whether the turn that ended was not stopped by a person. A
// run stopped at its deadline is cancelled too, and by nobody.
func (a *awayNotices) byItself() bool {
	return a.ended.Outcome != "canceled" || a.driver != nil && a.driver.Info().Reason == context.DeadlineExceeded.Error()
}

// promptID is the id of a question waiting for an answer.
func promptID(ev event.Event) string {
	switch p := ev.Payload.(type) {
	case event.Confirm:
		return p.ID
	case event.Choice:
		return p.ID
	case event.Checkpoint:
		return p.ID
	case event.SecretPrompt:
		return p.ID
	}
	return ""
}
