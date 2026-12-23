package core

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/guard"
)

func TestPendingPromptsUseCurrentStateAndRedact(t *testing.T) {
	t.Parallel()
	const canary = "sk-ant-abcdefgh1234"
	s := &Session{
		prompts: map[string]pendingConfirmation{
			"p2": {choice: &pendingChoice{title: "a choice", reasons: []string{"echo " + canary}, options: []event.ChoiceOption{{Key: "n"}}, reply: make(chan choiceReply, 1)}},
			"p1": {prompt: guard.Prompt{Detail: "contains " + canary, Egress: &guard.EgressScope{Class: "service", Host: canary, Method: "POST", Position: "body"}}, reply: make(chan guard.Approval, 1)},
		},
		secrets: map[string]pendingSecret{"s3": {class: "test", reply: make(chan secretReply, 1)}},
	}
	pending, err := s.PendingPrompts()
	if err != nil || len(pending) != 3 {
		t.Fatal(pending, err)
	}
	if pending[0].Kind != event.PromptConfirm || pending[1].Kind != event.PromptChoice || pending[2].Kind != event.PromptSecret {
		t.Fatal("unstable prompt order", pending)
	}
	raw, err := json.Marshal(pending)
	if err != nil || strings.Contains(string(raw), canary) {
		t.Fatal("unsafe snapshot", err)
	}
	// Display scope is redacted and isolated from the pending authorization data.
	scope := pending[0].Payload.(event.Confirm).Prompt.Egress
	if scope == nil || scope.Class != "service" || scope.Method != "POST" || scope.Position != "body" {
		t.Fatal("scope lost in snapshot", scope)
	}
	scope.Class = "changed"
	if s.prompts["p1"].prompt.Egress.Class != "service" {
		t.Fatal("snapshot mutated pending scope")
	}
	// Snapshots must not alias mutable slices in the core's pending state.
	pending[1].Payload.(event.Choice).Reasons[0] = "changed"
	if s.prompts["p2"].choice.reasons[0] != "echo "+canary {
		t.Fatal("snapshot mutated core")
	}
	if err := s.Answer("p1", "n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Answer("p2", "n"); err != nil {
		t.Fatal(err)
	}
	if err := s.SecretReply("s3", nil); err != nil {
		t.Fatal(err)
	}
	pending, err = s.PendingPrompts()
	if err != nil || len(pending) != 0 {
		t.Fatal("resolved prompt survived", pending, err)
	}
}

func TestCanceledPromptsRejectRepliesBeforeCleanup(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &Session{
		prompts: map[string]pendingConfirmation{"p1": {ctx: ctx, prompt: guard.Prompt{Path: "notes/a"}, reply: make(chan guard.Approval, 1)}},
		secrets: map[string]pendingSecret{"s2": {ctx: ctx, reply: make(chan secretReply, 1)}},
	}
	if s.AnswerFrom("p1", "y", "test-actor") == nil {
		t.Fatal("answered canceled prompt")
	}
	if s.SecretReplyFrom("s2", []byte("canary"), "test-actor") == nil {
		t.Fatal("answered canceled secret prompt")
	}
	if len(s.prompts["p1"].reply) != 0 || len(s.secrets["s2"].reply) != 0 {
		t.Fatal("queued canceled reply")
	}
}
