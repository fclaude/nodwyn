package core

import (
	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/config"
)

// A session a person can answer asks them less (ADR 35). approval.writes
// makes writes the pin lets through a standing approval (guard.FolderWrites,
// installed by newGuard); every other confirm goes to the person, or to
// "Don't ask" while it is on. The judge answers none: it left the loop on
// 2026-12-19 and is a tool a strategy or the model asks (ADR 46, amended).

// approval returns the session's [approval] settings, defaults filled in.
func (s *Session) approval() config.Approval {
	a, d := s.opts.Config.Approval, config.Default().Approval
	if a.Writes == "" {
		a.Writes = d.Writes
	}
	return a
}

// judgeKey is the handle of the key of the task's judge, or nil when it
// has none, the key is not stored, or it is not one the judge's API takes.
func (s *Session) judgeKey() *scheme.Handle {
	spec, ok := s.judgeSpec()
	if !ok {
		return nil
	}
	h, _ := s.judgeHandle(spec)
	return h
}
