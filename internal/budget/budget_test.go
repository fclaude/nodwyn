package budget

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
)

func testLimits() Limits {
	return Limits{ToolCalls: 5, Tokens: 100, Actions: 5, Wall: int64(2 * time.Hour)}
}

// A limit is an exact allowance: the operations up to it run and the next one
// stops the turn, cancelling its context.
func TestAnAllowanceIsUsedInFullThenStops(t *testing.T) {
	for name, charge := range map[string]func(*Turn, context.Context) error{
		"tool_calls": (*Turn).ToolCall, "actions": (*Turn).Action,
	} {
		ctx, turn, done := Start(context.Background(), testLimits())
		defer done()
		for i := range 5 {
			if err := charge(turn, ctx); err != nil {
				t.Fatalf("%s %d: %v", name, i, err)
			}
		}
		if ctx.Err() != nil {
			t.Fatalf("%s: stopped before the limit was passed", name)
		}
		err := charge(turn, ctx)
		var stop *Stop
		if !errors.As(err, &stop) || stop.Spend || stop.Reason != "hard stop: "+name+" budget reached" {
			t.Fatalf("%s: %v", name, err)
		}
		if !errors.Is(context.Cause(ctx), stop) || turn.state.ToolCalls+turn.state.Actions != 5 {
			t.Fatalf("%s: the stop did not cancel the turn, or went past the allowance", name)
		}
	}
}

// A batch of read-only calls charges the budget from one goroutine per call,
// and nothing is lost: run under -race.
func TestConcurrentChargesAreCounted(t *testing.T) {
	ctx, turn, done := Start(context.Background(), Limits{ToolCalls: 100})
	defer done()
	const calls = 24
	var wg sync.WaitGroup
	for range calls {
		wg.Go(func() {
			if err := turn.ToolCall(ctx); err != nil {
				t.Error(err)
			}
			turn.AddTokens(1, 1)
			turn.Snapshot()
		})
	}
	wg.Wait()
	if got := turn.Snapshot(); got.ToolCalls != calls || got.Tokens != 2*calls {
		t.Fatalf("counted %d calls and %d tokens, want %d and %d", got.ToolCalls, got.Tokens, calls, 2*calls)
	}
}

// A stop held back (Hold) is returned at once and cancels the turn only at the
// release: the calls of a concurrent batch that fit the limit run first.
func TestHoldDelaysTheCancellationOfAStop(t *testing.T) {
	ctx, turn, done := Start(context.Background(), Limits{ToolCalls: 1})
	defer done()
	release := turn.Hold()
	if err := turn.ToolCall(ctx); err != nil {
		t.Fatal(err)
	}
	err := turn.ToolCall(ctx)
	var stop *Stop
	if !errors.As(err, &stop) {
		t.Fatalf("want the stop, got %v", err)
	}
	if ctx.Err() != nil {
		t.Fatal("the turn was cancelled while the stop was held")
	}
	release()
	if !errors.Is(context.Cause(ctx), stop) {
		t.Fatalf("cancelled with %v, want the held stop", context.Cause(ctx))
	}
}

func TestTokensAndWall(t *testing.T) {
	limits := testLimits()
	limits.Wall = int64(80 * time.Millisecond)
	ctx, turn, done := Start(context.Background(), limits)
	defer done()
	if err := turn.Check(ctx); err != nil {
		t.Fatal(err)
	}
	// Nothing checks: the deadline alone ends a turn that is blocked.
	select {
	case <-ctx.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("the wall limit did not cancel")
	}
	if !strings.Contains(context.Cause(ctx).Error(), "wall") {
		t.Fatal(context.Cause(ctx))
	}
	// Tokens are measured after the work: usage past the limit is reported
	// as it was, and the next check stops, a finished answer's included.
	ctx, turn, done2 := Start(context.Background(), testLimits())
	defer done2()
	turn.AddTokens(20, 20)
	if err := turn.Check(ctx); err != nil {
		t.Fatal(err)
	}
	turn.AddTokens(40, 40)
	if err := turn.Check(ctx); err == nil {
		t.Fatal("reported tokens past the limit ignored")
	}
	if turn.state.Tokens != 120 {
		t.Fatal("usage was capped instead of reporting actual overshoot")
	}
	_, turn, done3 := Start(context.Background(), testLimits())
	defer done3()
	turn.state.Tokens = math.MaxInt64 - 1
	turn.AddTokens(3, -1)
	if turn.state.Tokens != math.MaxInt64 {
		t.Fatal("token accounting overflowed")
	}
}

// A turn that is already over charges nothing more, and says what ended it.
func TestACancelledTurnChargesNothing(t *testing.T) {
	parent, cancel := context.WithCancelCause(context.Background())
	ctx, turn, done := Start(parent, testLimits())
	defer done()
	why := errors.New("the person stopped it")
	cancel(why)
	if err := turn.ToolCall(ctx); !errors.Is(err, why) || turn.state.ToolCalls != 0 {
		t.Fatalf("%v, %d calls", err, turn.state.ToolCalls)
	}
}

// A spend limit counts what the task's earlier turns cost with this turn's
// known cost, and its stop says no later turn may start. A request whose cost
// is not known is not counted.
func TestSpendLimit(t *testing.T) {
	limits := testLimits()
	limits.Cost = Micros(2)
	ctx, turn, done := Start(context.Background(), limits)
	defer done()
	turn.SetEarlierCost(0.75)
	cost := 0.40
	turn.AddSpend(&cost)
	turn.AddSpend(nil)
	if err := turn.Check(ctx); err != nil {
		t.Fatalf("under the limit: %v", err)
	}
	if s := turn.Snapshot(); s.Cost != 0.40 || s.Unpriced != 1 || s.EarlierCost != 0.75 {
		t.Fatalf("spend: %+v", s)
	}
	cost = 1.0
	turn.AddSpend(&cost)
	err := turn.Check(ctx)
	var stop *Stop
	if !errors.As(err, &stop) || !stop.Spend || !strings.Contains(stop.Reason, "$2.15 of $2.00") {
		t.Fatalf("past the limit: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("the spend stop did not cancel the turn")
	}

	// Off unless set: no cost is ever too much.
	ctx, turn, done = Start(context.Background(), testLimits())
	defer done()
	cost = 1e9
	turn.AddSpend(&cost)
	if err := turn.Check(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestAmounts(t *testing.T) {
	for n, want := range map[int64]string{0: "$0.00", Micros(2.5): "$2.50", 1234: "$0.0012"} {
		if got := Amount("cost", n); got != want {
			t.Errorf("Amount(%d) = %s, want %s", n, got, want)
		}
	}
	if Amount("wall", int64(time.Minute)) != "1m0s" || Amount("tokens", 7) != "7" {
		t.Fatal("other amounts changed")
	}
}

// The judge's cost counts against a spend limit; its tokens are not the
// model's, so nothing here takes them.
func TestJudgeRequests(t *testing.T) {
	limits := testLimits()
	limits.Cost = Micros(0.5)
	ctx, turn, done := Start(context.Background(), limits)
	defer done()
	cost := 0.6
	turn.AddJudge(&cost)
	turn.AddJudge(nil)
	if s := turn.Snapshot(); s.JudgeCost != 0.6 || s.JudgeUnpriced != 1 || s.Tokens != 0 || s.Cost != 0 {
		t.Fatalf("state %+v", s)
	}
	var stop *Stop
	if err := turn.Check(ctx); !errors.As(err, &stop) || !stop.Spend {
		t.Fatalf("judge spend past the limit: %v", err)
	}
}

// A prompt token the provider read from its cache counts a tenth against
// the token budget; one it does not report on counts in full.
func TestCachedPromptTokensCountATenth(t *testing.T) {
	n := func(v int) *int { return &v }
	for _, c := range []struct {
		prompt int
		cached *int
		want   int
	}{
		{100000, n(90000), 19000},
		{100000, nil, 100000},
		{100000, n(0), 100000},
		{500, n(900), 50}, // never more cached than the prompt
		{0, n(10), 0},
	} {
		if got := CountedPrompt(c.prompt, c.cached); got != c.want {
			t.Errorf("CountedPrompt(%d, %v) = %d, want %d", c.prompt, c.cached, got, c.want)
		}
	}
}

// A turn whose four limits are off (a task whose limits a person turned
// off, ADR 49) has no deadline, however much it does; the
// spend limit, which stays, still stops it.
func TestLimitsOffLeaveOnlyTheSpendLimit(t *testing.T) {
	limits := Limits{Cost: Micros(1)}
	ctx, turn, done := Start(context.Background(), limits)
	defer done()
	if _, ok := ctx.Deadline(); ok {
		t.Fatal("a turn with no wall limit has a deadline")
	}
	for i := 0; i < 1000; i++ {
		if err := turn.ToolCall(ctx); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if err := turn.Action(ctx); err != nil {
			t.Fatalf("action %d: %v", i, err)
		}
	}
	turn.AddTokens(math.MaxInt32, math.MaxInt32)
	if err := turn.Check(ctx); err != nil {
		t.Fatalf("tokens with no limit: %v", err)
	}
	cost := 2.0
	turn.AddSpend(&cost)
	var stop *Stop
	if err := turn.Check(ctx); !errors.As(err, &stop) || !stop.Spend {
		t.Fatalf("the spend limit did not stop a turn with no other limit: %v", err)
	}
}
