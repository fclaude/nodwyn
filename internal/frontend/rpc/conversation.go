package rpc

type conversationSearchParams struct {
	ID    string `json:"id"`
	Query string `json:"query"`
	Scope string `json:"scope,omitempty"`
	Limit int    `json:"limit,omitempty"`
}
type logContextParams struct {
	ID  string `json:"id"`
	Seq uint64 `json:"seq"`
}

func (s *server) searchConversation(p conversationSearchParams, _ *peer) (any, *rpcError) {
	if p.ID == "" {
		return nil, failure(-32602, "id is required")
	}
	if p.Scope == "" {
		p.Scope = "conversation"
	}
	if p.Limit == 0 {
		p.Limit = 20
	}
	if p.Limit < 1 || p.Limit > 20 || (p.Scope != "conversation" && p.Scope != "earlier") {
		return nil, failure(-32602, "scope must be conversation or earlier; limit must be 1..20")
	}
	store := s.store()
	// A first search may build derived word indexes. It must not hold up
	// lifecycle operations for other clients while reading these logs.
	var result any
	var err error
	s.slow("", func() { result, err = store.SearchConversations(p.ID, p.Scope, p.Query, p.Limit) })
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return result, nil
}
func (s *server) readContext(p logContextParams, _ *peer) (any, *rpcError) {
	if p.ID == "" || p.Seq == 0 {
		return nil, failure(-32602, "id and seq are required")
	}
	result, err := s.store().ReadContext(p.ID, p.Seq)
	if err != nil {
		return nil, failure(-32000, err.Error())
	}
	return result, nil
}
