package rpc

import "github.com/fclaude/nodwyn/internal/core"

// Shared parameter types also generate the wire schema. Credentials are only
// decoded here, never included in a response, model message or diagnostic.
type answerParams struct {
	ID       string `json:"id"`
	PromptID string `json:"prompt_id"`
	Reply    string `json:"reply"`
}
type bindingParams struct {
	ID       string `json:"id"`
	PromptID string `json:"prompt_id"`
}
type approveAllParams struct {
	ID string `json:"id"`
	On bool   `json:"on"`
}
type secretParams struct {
	ID       string `json:"id"`
	PromptID string `json:"prompt_id"`
	Secret   string `json:"secret"`
}

// answerPrompt answers a prompt that waits in an open session, with apply, on
// behalf of the peer the operating system identified.
func (s *server) answerPrompt(id, prompt string, client *peer, apply func(*core.Session) error) (any, *rpcError) {
	if client.actor == "" {
		return nil, failure(-32003, "Peer identity is unavailable")
	}
	if id == "" || prompt == "" {
		return nil, failure(-32602, "id and prompt_id are required")
	}
	owned, ok := s.sessions[id]
	if !ok {
		return nil, failure(-32002, "Session is not open in this daemon")
	}
	if err := apply(owned.session); err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}

func (s *server) answer(p answerParams, client *peer) (any, *rpcError) {
	return s.answerPrompt(p.ID, p.PromptID, client, func(session *core.Session) error {
		return session.AnswerFrom(p.PromptID, p.Reply, client.actor)
	})
}

func (s *server) createBinding(p bindingParams, client *peer) (any, *rpcError) {
	return s.answerPrompt(p.ID, p.PromptID, client, func(session *core.Session) error {
		return session.CreateBinding(p.PromptID, client.actor)
	})
}

func (s *server) answerSecret(p secretParams, client *peer) (any, *rpcError) {
	return s.answerPrompt(p.ID, p.PromptID, client, func(session *core.Session) error {
		secret := []byte(p.Secret)
		defer clear(secret)
		return session.SecretReplyFrom(p.PromptID, secret, client.actor)
	})
}

// approveAll turns "don't ask" on or off for an open session: its ordinary
// writes and commands are approved without a prompt. Turning it on widens
// what the session does unasked, so like a run that answers itself it is
// for the computer nodwyn runs on, or a device with the person's passkey
// (ADR 30): a device that only answers may only turn it off. It is turned on
// only while Settings offers it (approval.dont_ask, off by default; ADR 17);
// turning it off is always allowed.
func (s *server) approveAll(p approveAllParams, client *peer) (any, *rpcError) {
	if client.actor == "" {
		return nil, failure(-32003, "Peer identity is unavailable")
	}
	open, ok := s.sessions[p.ID]
	if !ok {
		return nil, failure(-32002, "Session is not open in this daemon")
	}
	if p.On {
		if why := client.refuseDevice("Approving without asking is turned on only on the computer nodwyn runs on, not from a paired device"); why != nil {
			return nil, why
		}
	}
	if p.On && !s.options.Config.Approval.DontAsk {
		return nil, failure(-32602, "Don't ask is not offered: turn it on in Settings › General › Approvals first")
	}
	if err := open.session.SetApproveAll(p.On, client.actor); err != nil {
		return nil, failure(-32000, err.Error())
	}
	return struct{}{}, nil
}
