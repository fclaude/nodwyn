package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// followBudget reads a turn to its end, answering every confirm yes.
func followBudget(t *testing.T, s *Session) []event.Event {
	t.Helper()
	var result []event.Event
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-s.Events():
			result = append(result, ev)
			switch ev.Kind {
			case event.PromptConfirm:
				if err := s.Answer(ev.Payload.(event.Confirm).ID, "y"); err != nil {
					t.Fatal(err)
				}
			case event.Status:
				if ev.Payload.(event.StatusInfo).State == "idle" {
					return result
				}
			}
		case <-timeout:
			s.Abort()
			t.Fatal("budget turn did not finish")
		}
	}
}

// A task's tool-call limit stops a batch at it (ADR 18 §2): the calls past it are answered, not run,
// and the next turn starts from none used.
func TestToolCallLimitStopsABatch(t *testing.T) {
	t.Parallel()
	var calls []fake.ToolCall
	for i := 0; i < 4; i++ {
		calls = append(calls, fake.ToolCall{ID: fmt.Sprint(i), Name: "fs-list", Args: map[string]any{"path": "."}})
	}
	srv := fake.NewT(t, fake.Turn{ToolCalls: calls}, fake.Turn{Content: "next turn"})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	o.Limits = &LimitsChoice{Limits: budget.Task{ToolCalls: 3}}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Send("run")
	events := followBudget(t, s)
	executed, results := 0, 0
	for _, ev := range events {
		switch ev.Kind {
		case string(log.KindToolCall):
			executed++
		case string(log.KindToolResult):
			results++
		}
	}
	if executed != 3 || results != 4 {
		t.Fatalf("calls=%d results=%d", executed, results)
	}
	if err := s.Send("new approach"); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s)
}

func TestBudgetNestedActionsCannotBeCaughtOrHidden(t *testing.T) {
	t.Parallel()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Limits = &LimitsChoice{Limits: budget.Task{Actions: 2}}
	os.MkdirAll(filepath.Join(o.Repo, ".nodwyn"), 0700)
	os.WriteFile(filepath.Join(o.Repo, ".nodwyn", "init.scm"), []byte(`
(register-tool "write-many" (lambda ()
 (guard (e (else (fs-write "caught" "should not run")))
  (fs-write "a" "one") (fs-write "b" "two") (fs-write "c" "three")))
 '((doc . "Write files") (params . ())))`), 0600)
	srv := fake.NewT(t, fake.Turn{ToolCalls: []fake.ToolCall{{ID: "wrapped", Name: "write-many", Args: map[string]any{}}}})
	defer srv.Close()
	o.Provider = llm.NewOllama(srv.URL)
	s, err := newInitSession(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Send("write files")
	events := followBudget(t, s)
	for _, name := range []string{"a", "b"} {
		if _, err := os.Stat(filepath.Join(o.Repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"c", "caught"} {
		if _, err := os.Stat(filepath.Join(o.Repo, name)); !os.IsNotExist(err) {
			t.Fatalf("executed forbidden action %s", name)
		}
	}
	found := false
	for _, ev := range events {
		if ev.Kind == event.Error && strings.Contains(ev.Payload.(event.ErrorInfo).Err, "actions budget") {
			found = true
		}
	}
	if !found {
		t.Fatal("hard action stop was not visible")
	}
}

func TestToolCallAndTokenLimitsStop(t *testing.T) {
	t.Parallel()
	for _, dimension := range []string{"tool_calls", "tokens"} {
		t.Run(dimension, func(t *testing.T) {
			o := diskOptions(t)
			if dimension == "tool_calls" {
				o.Limits = &LimitsChoice{Limits: budget.Task{ToolCalls: 1}}
			} else {
				o.Limits = &LimitsChoice{Limits: budget.Task{Tokens: 200}}
			}
			srv := fake.NewT(t, fake.Turn{ToolCalls: []fake.ToolCall{{ID: "a", Name: "fs-list", Args: map[string]any{"path": "."}}, {ID: "b", Name: "fs-list", Args: map[string]any{"path": "."}}}})
			defer srv.Close()
			o.Provider = llm.NewOllama(srv.URL)
			s, err := New(o)
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			s.Send("work")
			events := followBudget(t, s)
			calls := 0
			for _, ev := range events {
				if ev.Kind == string(log.KindToolCall) {
					calls++
				}
			}
			if dimension == "tokens" && calls != 0 {
				t.Fatal("tools ran past token ceiling")
			}
			if dimension == "tool_calls" && calls != 1 {
				t.Fatalf("calls %d", calls)
			}
		})
	}
}

type waitingProvider struct{}

func (waitingProvider) Ping(context.Context) (string, error) { return "test", nil }
func (waitingProvider) Name() string                         { return "waiting" }
func (waitingProvider) Chat(ctx context.Context, _ llm.Request, _ func(llm.Delta)) (*llm.Response, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestBudgetWallCancelsBlockedModel(t *testing.T) {
	t.Parallel()
	o := diskOptions(t)
	o.Provider = waitingProvider{}
	o.Limits = &LimitsChoice{Limits: budget.Task{Wall: int64(100 * time.Millisecond)}}
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Send("wait")
	events := followBudget(t, s)
	found := false
	for _, ev := range events {
		if ev.Kind == event.Error && strings.Contains(ev.Payload.(event.ErrorInfo).Err, "wall budget") {
			found = true
		}
	}
	if !found {
		t.Fatal("wall stop not surfaced")
	}
}

func TestDeniedCallsDoNotConsumeActionBudget(t *testing.T) {
	t.Parallel()
	o := diskOptions(t)
	o.Limits = &LimitsChoice{Limits: budget.Task{Actions: 1}}
	must.MkdirAll(t, filepath.Join(o.Repo, ".nodwyn"), 0700)
	must.WriteFile(t, filepath.Join(o.Repo, ".nodwyn", "init.scm"), []byte(`
(register-check "no-a" "deny" (lambda (name args) (and (equal? name "fs-write") (equal? (car args) "a"))))`), 0600)
	srv := fake.NewT(t, fake.Turn{ToolCalls: []fake.ToolCall{{ID: "a", Name: "fs-write", Args: map[string]any{"path": "a", "content": "denied"}}, {ID: "b", Name: "fs-write", Args: map[string]any{"path": "b", "content": "allowed"}}}}, fake.Turn{Content: "done"})
	defer srv.Close()
	o.Provider = llm.NewOllama(srv.URL)
	s, err := newInitSession(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	s.Send("write")
	followBudget(t, s)
	if _, err := os.Stat(filepath.Join(o.Repo, "a")); !os.IsNotExist(err) {
		t.Fatal("denied write ran")
	}
	if _, err := os.Stat(filepath.Join(o.Repo, "b")); err != nil {
		t.Fatal("denial consumed authorized action budget:", err)
	}
}
