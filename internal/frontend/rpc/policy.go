package rpc

import "github.com/fclaude/nodwyn/internal/core"

type policyReadParams struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type policyWriteParams struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Revision string `json:"revision"`
	Content  string `json:"content"`
}

func (s *server) policyRead(p policyReadParams, client *peer) (any, *rpcError) {
	return s.policy(p.ID, func(session *core.Session) (string, error) { return session.ReadPolicy(p.Name, client.actor) })
}

func (s *server) policyWrite(p policyWriteParams, client *peer) (any, *rpcError) {
	return s.policy(p.ID, func(session *core.Session) (string, error) {
		return session.WritePolicy(p.Name, p.Revision, p.Content, client.actor)
	})
}

// policy starts an operation on an idle session's policy files; the outcome is
// a policy.result event.
func (s *server) policy(id string, start func(*core.Session) (string, error)) (any, *rpcError) {
	owned, rerr := s.idle(id, "editing policy")
	if rerr != nil {
		return nil, rerr
	}
	operation, err := start(owned.session)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return inspectionStarted{operation}, nil
}
