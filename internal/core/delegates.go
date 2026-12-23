package core

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/loop"
)

// DelegateChoice names the configured models a task's model may hand work to
// (ADR 27, amended 2026-10-09), and who chose them, for the log.
type DelegateChoice struct {
	Models []string
	Actor  string
}

// checkDelegates says why names cannot be a task's delegates, or returns them
// sorted without repeats. The model the task talks to needs no listing: it is
// the one delegating, and "control" is that model.
func checkDelegates(c config.Config, names []string) ([]string, error) {
	var out []string
	for _, n := range names {
		if _, ok := c.Models[n]; !ok || n == loop.ControlModel {
			return nil, fmt.Errorf("delegates: no model %q is configured; configured models: %s", n, strings.Join(slices.Sorted(maps.Keys(c.Models)), ", "))
		}
		out = append(out, n)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// initialDelegates are the models a session opened with: those it was given,
// else none.
func initialDelegates(o Options) []string {
	if o.Delegates == nil {
		return nil
	}
	return o.Delegates.Models
}

// keepConfigured is names without those config.toml no longer has.
func keepConfigured(c config.Config, names []string) []string {
	var out []string
	for _, n := range names {
		if _, ok := c.Models[n]; ok && n != loop.ControlModel {
			out = append(out, n)
		}
	}
	return out
}

// Delegates are the models the task may hand work to, sorted.
func (s *Session) Delegates() []string { return slices.Clone(s.delegates) }
