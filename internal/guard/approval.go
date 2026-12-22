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

// Unattended is the actor recorded for an answer nobody gave: the session has
// nobody to ask, and answered as it was started to.
const Unattended = "unattended"

// Nobody has c answer for a session with nobody to ask, and says so in the
// record: without it a refusal there read as the person's.
func Nobody(c Confirmer) Confirmer { return nobody{c} }

type nobody struct{ Confirmer }

func (n nobody) ConfirmApproval(ctx context.Context, p Prompt) (Approval, error) {
	allowed, err := n.Confirm(ctx, p)
	return Approval{Allowed: allowed, Actor: Unattended}, err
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

// ApprovalOptions describes the answers beyond "once" one confirmation may
// offer. It is display metadata, not a grant; core checks the still-pending
// prompt again.
type ApprovalOptions struct {
	Binding bool `json:"binding"`
}

// ApprovalOptions says which answers beyond "once" this prompt may offer:
// saving the proposed binding, unless it is a security prompt. A write or
// a command has no standing answer: a write in the folder goes ahead
// unless approval.writes asks, a command in the work box is not asked
// about, and with the box off each is answered once (ADR 65, amended
// 2026-12-10 and 2026-12-19).
func (p Prompt) ApprovalOptions() ApprovalOptions {
	return ApprovalOptions{Binding: !p.Security && p.Binding != nil}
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
