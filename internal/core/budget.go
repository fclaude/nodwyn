package core

import (
	"context"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/budget"
)

// turnGate leaves authorization with guard, then accounts for actual host
// actions. A Scheme wrapper cannot hide several host actions behind one tool.
// Before either, a turn that must plan may not act until it has (plan.go).
type turnGate struct {
	scheme.Gate
	s *Session
}

func (g turnGate) Before(ctx context.Context, p *scheme.Prim, args []scheme.Value) error {
	if err := g.s.unplanned(p); err != nil {
		return err
	}
	if err := g.s.leaves(p); err != nil {
		return err
	}
	if err := g.Gate.Before(ctx, p, args); err != nil {
		return err
	}
	t := budget.From(ctx)
	if t == nil || !p.Meta.Host {
		return nil
	}
	if !p.Meta.Irreversible {
		return t.Check(ctx)
	}
	return t.Action(ctx)
}
