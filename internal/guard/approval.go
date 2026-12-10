package guard

import "context"

// Approval is the reply and its provenance, not an independent permission.
// The guard still evaluates all policy before asking for this receipt.
type Approval struct {
	Allowed  bool
	Actor    string
	PromptID string
	Scope    string // once, turn, session
}

// AttributedConfirmer is an optional extension of the boolean Confirmer. The
// plain boolean interface remains available to embedded hosts and existing
// checkers; transports that know the answering actor can supply a receipt.
type AttributedConfirmer interface {
	ConfirmApproval(context.Context, Prompt) (Approval, error)
}

// notAsking marks a context whose confirms nobody is asked (WithoutAsking).
type notAsking struct{}

// WithoutAsking returns ctx under which every confirm is answered no
// without putting it to anyone, and recorded so. An index build reads every
// file of a repository through the guard, and must not ask a person once
// per file (ADR 50). It only ever turns a confirm into a refusal.
func WithoutAsking(ctx context.Context) context.Context {
	return context.WithValue(ctx, notAsking{}, true)
}

func (g *Guard) confirm(ctx context.Context, p Prompt) (Approval, error) {
	if c, ok := g.confirmer.(AttributedConfirmer); ok {
		return c.ConfirmApproval(ctx, p)
	}
	allowed, err := g.confirmer.Confirm(ctx, p)
	return Approval{Allowed: allowed}, err
}

// ApprovalOptions describes the wider scopes available for one confirmation.
// It is display metadata, not a grant; core checks the still-pending prompt again.
type ApprovalOptions struct {
	Session bool   `json:"session"`
	Target  string `json:"target"`
	Kind    string `json:"kind"`
	Turn    bool   `json:"turn"`
	Binding bool   `json:"binding"`
}

// ApprovalOptions says which answers beyond "once" this prompt may offer:
// saving the proposed binding, unless it is a security prompt; and, unless
// it is a security prompt or touches a protected path, approving a write's
// directory for the session or the rest of the turn. A command has no
// standing answer: in the work box it is not asked about, and with the box
// off each is answered once (ADR 65, amended 2026-12-10).
func (p Prompt) ApprovalOptions() ApprovalOptions {
	options := ApprovalOptions{Binding: !p.Security && p.Binding != nil}
	if p.Security || IsProtected(p.Path) {
		return options
	}
	if p.Path != "" {
		options.Turn, options.Session = true, true
		options.Kind, options.Target = "write", DirPrefix(p.Path)
	}
	return options
}

// Ordinary reports whether p is an ordinary write or command: not a
// security confirm and not a protected path. These are what "don't ask"
// answers (ADR 17), whether or not a standing approval could cover them.
// git-land is one too, though it names no path or command line: the person
// who switched "don't ask" on has said to stop asking about the work they
// watch, and landing it is the end of that work (ADR 34, amended). It
// matches by name as core's upload does; an MCP tool is named server/tool,
// so none can take it.
func (p Prompt) Ordinary() bool {
	if p.Security || IsProtected(p.Path) {
		return false
	}
	return p.Path != "" || len(p.Argv) > 0 || p.Prim == landPrim
}

// landPrim is the primitive that lands a worktree session's work.
const landPrim = "git-land"
