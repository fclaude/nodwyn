// Package budget bounds one supervised turn (ADR 18): it counts what the turn
// uses, and stops it at a limit.
//
// A turn is measured in four dimensions: tool calls, model tokens,
// irreversible actions and wall time. A fifth, spend, counts the known cost
// of the whole task, not one turn. Reaching a limit stops the turn and
// cancels its context; nothing asks first. A limit of 0 is none, and none is
// set unless a person set it (Task, ADR 49).
package budget

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"
)

// Limits are a turn's ceilings in every dimension, each 0 for none. Wall is
// nanoseconds, Cost millionths of a US dollar (Micro).
type Limits struct{ ToolCalls, Tokens, Actions, Wall, Cost int64 }

// Micro is one US dollar in a cost limit's unit.
const Micro = 1_000_000

// Micros converts US dollars to a cost limit's unit.
func Micros(usd float64) int64 { return int64(math.Round(usd * Micro)) }

// Amount writes a dimension's value as a person reads it: a duration for
// wall time, dollars for cost, a count otherwise.
func Amount(dimension string, n int64) string {
	switch dimension {
	case "wall":
		return time.Duration(n).String()
	case "cost":
		usd := float64(n) / Micro
		if usd != 0 && usd < 0.01 {
			return fmt.Sprintf("$%.4f", usd)
		}
		return fmt.Sprintf("$%.2f", usd)
	}
	return strconv.FormatInt(n, 10)
}

// State is what a turn has used so far.
type State struct {
	ToolCalls, Tokens, Actions int64
	// Cost is what the turn's model requests cost, in USD, as far as known;
	// Unpriced counts the requests whose cost is not. EarlierCost is what the
	// task's earlier turns cost, which a spend limit counts with Cost.
	Cost, EarlierCost float64
	Unpriced          int64
	// JudgeCost and JudgeUnpriced are the same for the judge's requests
	// ([judge] price_*, else its provider's). Judge tokens are not model
	// tokens, so the token budget leaves them out; a spend limit counts
	// JudgeCost.
	JudgeCost     float64
	JudgeUnpriced int64
}

// Stop ends a turn that reached a limit. Drivers may start a new bounded turn
// after one, but not after the spend limit's (Spend), which is the task's: a
// later turn would start past it.
type Stop struct {
	Spend  bool
	Reason string
}

func (s *Stop) Error() string { return s.Reason }

// Turn accounts for one turn. It travels in the turn's context (From), so
// the loop and the guard's gate charge the same budget.
//
// A batch of read-only calls runs concurrently (ADR 57), so the gate of each
// charges the budget from its own goroutine: mu serialises the exported
// methods, and the unexported ones assume it is held.
type Turn struct {
	mu     sync.Mutex
	limits Limits
	state  State
	start  time.Time
	cancel context.CancelCauseFunc
	// holding is set by Hold: a stop is returned as usual, but the turn's
	// context is cancelled with it only at the release, held until then.
	holding bool
	held    error
}
type contextKey struct{}

// Hold keeps a stop from cancelling the turn's context until the returned
// function is called, which cancels it with the first stop held, if any. The
// loop reserves the tool calls of a concurrent batch before any runs: a limit
// that falls in the middle of the batch must stop the turn after the calls
// before it, which fit, have run, as it does when they run one by one, and not
// cancel them before they begin.
func (t *Turn) Hold() (release func()) {
	t.mu.Lock()
	t.holding, t.held = true, nil
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.holding = false
		if t.held != nil {
			t.cancel(t.held)
			t.held = nil
		}
	}
}

// fire cancels the turn's context with err as the cause, or holds it back
// (Hold).
func (t *Turn) fire(err error) {
	if t.holding {
		if t.held == nil {
			t.held = err
		}
		return
	}
	t.cancel(err)
}

// Start binds the budget to the turn context. A wall limit also cancels
// blocked model calls, tools and confirmations; without one, a turn may wait
// for a person as long as it takes. Limits must be validated by
// configuration. Call the returned cleanup function on every exit.
func Start(parent context.Context, limits Limits) (context.Context, *Turn, context.CancelFunc) {
	deadline, stopTimer := parent, context.CancelFunc(func() {})
	if limits.Wall > 0 {
		deadline, stopTimer = context.WithTimeoutCause(parent, time.Duration(limits.Wall), &Stop{Reason: "hard stop: wall budget reached"})
	}
	ctx, cancel := context.WithCancelCause(deadline)
	t := &Turn{limits: limits, start: time.Now(), cancel: cancel}
	return context.WithValue(ctx, contextKey{}, t), t, func() {
		cancel(nil)
		stopTimer()
	}
}

// From returns the budget Start bound to ctx, or nil if there is none.
func From(ctx context.Context) *Turn {
	t, _ := ctx.Value(contextKey{}).(*Turn)
	return t
}

// limit stops the turn if used has reached a dimension's limit, when it has
// one: it cancels the turn's context with the Stop as cause.
func (t *Turn) limit(ctx context.Context, dimension string, used, limit int64) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	if limit <= 0 || used < limit {
		return nil
	}
	err := &Stop{Reason: "hard stop: " + dimension + " budget reached"}
	if dimension == "cost" {
		err = &Stop{Spend: true, Reason: "hard stop: spend limit reached (" + Amount("cost", used) + " of " + Amount("cost", limit) + " known)"}
	}
	t.fire(err)
	return err
}

// spent is the task's known cost so far, the judge's included, in the cost
// limit's unit.
func (t *Turn) spent() int64 {
	return Micros(t.state.EarlierCost + t.state.Cost + t.state.JudgeCost)
}

// AddJudge records what one judge request cost (nil: not priced). Like
// AddSpend it stops nothing itself.
func (t *Turn) AddJudge(cost *float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cost != nil && *cost >= 0 {
		t.state.JudgeCost += *cost
	} else {
		t.state.JudgeUnpriced++
	}
}

// Snapshot is what the turn has used so far.
func (t *Turn) Snapshot() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.state
}

// SetEarlierCost tells the turn what the task's earlier turns cost, for the
// spend limit. Call it before the turn's work.
func (t *Turn) SetEarlierCost(usd float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.state.EarlierCost = usd
}

// Check stops the turn at a limit it has reached in wall time, tokens or
// spend, which are measured after the work. It runs at operation boundaries,
// and once more when the model has finished; the wall limit's deadline runs
// all the while.
func (t *Turn) Check(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.check(ctx)
}

func (t *Turn) check(ctx context.Context) error {
	if err := t.limit(ctx, "wall", int64(time.Since(t.start)), t.limits.Wall); err != nil {
		return err
	}
	if err := t.limit(ctx, "tokens", t.state.Tokens, t.limits.Tokens); err != nil {
		return err
	}
	return t.limit(ctx, "cost", t.spent(), t.limits.Cost)
}

// ToolCall charges one tool call, checking every limit first.
func (t *Turn) ToolCall(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.limit(ctx, "tool_calls", t.state.ToolCalls, t.limits.ToolCalls); err != nil {
		return err
	}
	if err := t.check(ctx); err != nil {
		return err
	}
	t.state.ToolCalls++
	return nil
}

// Action charges one irreversible action, a write or a command, checking
// every limit first.
func (t *Turn) Action(ctx context.Context) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.limit(ctx, "actions", t.state.Actions, t.limits.Actions); err != nil {
		return err
	}
	if err := t.check(ctx); err != nil {
		return err
	}
	t.state.Actions++
	return nil
}

// cachedTokenShare is how many cached prompt tokens the token budget counts
// as one: a provider reads them from its prompt cache instead of processing
// them again, and prices them at about a tenth. Counted in full, a long
// conversation on a model with a large context reached a limit of 2 million
// tokens in minutes while nine tenths of what it counted came from cache.
const cachedTokenShare = 10

// CountedPrompt is how many of a request's prompt tokens the token budget
// counts, cached of them read from the provider's prompt cache (nil: not
// reported, and all of them count).
func CountedPrompt(prompt int, cached *int) int {
	if cached == nil || *cached <= 0 || prompt <= 0 {
		return prompt
	}
	c := min(*cached, prompt)
	return prompt - c + c/cachedTokenShare
}

// AddTokens accounts for observed usage, prompt as CountedPrompt counts it.
// It stops nothing itself: the next Check applies the limit.
func (t *Turn) AddTokens(prompt, output int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, n := range []int{prompt, output} {
		if n > 0 {
			if int64(n) > math.MaxInt64-t.state.Tokens {
				t.state.Tokens = math.MaxInt64
			} else {
				t.state.Tokens += int64(n)
			}
		}
	}
}

// AddSpend records one model request's cost (nil: not known). It stops
// nothing itself: the next Check applies the spend limit. A cost not known is
// not counted, so a spend limit sees only priced requests.
func (t *Turn) AddSpend(cost *float64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if cost != nil && *cost >= 0 {
		t.state.Cost += *cost
	} else {
		t.state.Unpriced++
	}
}
