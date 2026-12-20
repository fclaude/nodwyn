package guard

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/fclaude/brote/scheme"
)

// Protected paths hold code that later runs with the person's authority:
// a write to one is a security confirm, which nothing answers but a
// person.
var Protected = []string{".nodwyn/", ".github/", ".gitea/", "scripts/", "Makefile", ".git/"}

// IsProtected reports whether rel is one of the always-prompt paths. Case
// is ignored: on a case-insensitive file system (macOS's default) .GIT/hooks
// is .git/hooks.
func IsProtected(rel string) bool {
	rel = strings.ToLower(filepath.ToSlash(filepath.Clean(rel)))
	for _, p := range Protected {
		p = strings.ToLower(p)
		if strings.HasSuffix(p, "/") {
			if strings.HasPrefix(rel, p) || rel+"/" == p {
				return true
			}
		} else if rel == p {
			return true
		}
	}
	return false
}

// nodwynFolder reports whether rel, a protected path, is in nodwyn's own
// folder of the repository. Case is
// ignored, as IsProtected ignores it.
func nodwynFolder(rel string) bool {
	rel = strings.ToLower(filepath.ToSlash(filepath.Clean(rel)))
	return strings.HasPrefix(rel, ".nodwyn/") || rel == ".nodwyn"
}

// BoxKept are the paths of a workspace a command in the work box reads but
// does not write: nodwyn's own state in it, the worktrees of the
// repository's other tasks and the versions the file tools kept. Git tracks
// neither, so no merge, checkout or pull needs to write them. Everything
// else in the workspace is the task's, scripts/, the Makefile, CI's
// definitions and the rest of .nodwyn/ among them (ADR 65, amended
// 2026-12-17): they were read-only until a fast-forward that changed
// scripts/ stopped half-way, and a command could commit a change to any of
// them through git's index all the same. What nodwyn loads from .nodwyn/ it
// loads only at a revision the person reviewed (config.ProjectTrusted).
var BoxKept = []string{".nodwyn/worktrees/", ".nodwyn/versions/"}

// boxRefuses reports whether rel, a protected path, is one a command in the
// work box cannot write either: the repository's git directory, whose
// hooks and configuration nodwyn's own git runs outside the box, or one of
// BoxKept. Case is ignored, as IsProtected ignores it.
func boxRefuses(rel string) bool {
	rel = strings.ToLower(filepath.ToSlash(filepath.Clean(rel)))
	if strings.HasPrefix(rel, ".git/") || rel == ".git" {
		return true
	}
	for _, p := range BoxKept {
		if strings.HasPrefix(rel, p) || rel+"/" == p {
			return true
		}
	}
	return false
}

// ProtectedPaths makes every write to a protected path a security confirm.
// Those files hold code that later runs with the user's authority — git
// hooks, CI definitions, the Makefile and scripts, and .nodwyn/init.scm, which
// nodwyn loads as the user — so each write needs a person: no standing or
// turn approval waives it, and unattended runs (AutoAllow) refuse it.
type ProtectedPaths struct {
	Root string // the repository; paths are judged relative to it
	// Mounts are judged relative to their own folder: a mounted repository's
	// .git/hooks is as protected as the root's.
	Mounts []Mount
	// Sandbox is sandbox mode (ADR 55): the machine is a disposable sandbox
	// nobody's authority outlives, so of the protected paths only nodwyn's
	// own folder (.nodwyn/) still needs a
	// person; a task's Makefile, scripts/ and .git/ are the task's.
	Sandbox bool
	// Box is a session whose commands run in a work box (ADR 65, amended
	// 2026-12-17 and 2026-12-18): the workspace is the task's, and the
	// file tools ask where the box refuses a command and nowhere else. A
	// command writes the Makefile, scripts/, CI's definitions and
	// .nodwyn/'s files as it writes any file, so a question about them
	// from the file tools alone was one a shell line answered: a model
	// that wrote a scratch file under .nodwyn/ was asked, and wrote it
	// with cat when it was not. Git's directory and BoxKept still need a
	// person.
	Box bool
}

// Name identifies the checker in the log.
func (ProtectedPaths) Name() string { return "protected-path" }

// Check judges the path as the repository pin does: absolute paths and
// symbolic links are resolved first, so neither reaches a protected file
// under another name.
func (pp ProtectedPaths) Check(_ context.Context, p *scheme.Prim, args []scheme.Value) Decision {
	raw, ok := WritePath(p, args)
	if !ok {
		return Decision{Verdict: Allow}
	}
	rel := raw
	if r, ok := (RepoPin{Root: pp.Root, Mounts: pp.Mounts}).MountRel(raw); ok {
		rel = r
	} else if abs := (RepoPin{Root: pp.Root}).Resolve(raw); abs != "" {
		if r, err := filepath.Rel(resolveExisting(pp.Root), resolveExisting(abs)); err == nil {
			rel = r
		}
	}
	if !IsProtected(rel) || pp.Sandbox && !nodwynFolder(rel) || pp.Box && !boxRefuses(rel) {
		return Decision{Verdict: Allow}
	}
	return Decision{Verdict: Confirm, Security: true,
		Reason: "protected path " + filepath.ToSlash(rel) + ": it holds code that later runs with your authority"}
}

// WritePath returns the repository-relative path of a write primitive
// application, or ok=false. A write is irreversible, with a path role and
// something to put there: a payload role (fs-write's content) or a source
// role (the document doc-export converts).
func WritePath(p *scheme.Prim, args []scheme.Value) (string, bool) {
	if !p.Meta.Irreversible {
		return "", false
	}
	path, payload := -1, false
	for i, pa := range p.Meta.Params {
		switch pa.Role {
		case "path":
			path = i
		case "payload", "source":
			payload = true
		}
	}
	if path < 0 || !payload || path >= len(args) || args[path].Kind != scheme.KString {
		return "", false
	}
	return args[path].S, true
}

// ScratchWrites approves, as standing, every write inside the session's
// scratch directory: it is outside the repository and removed when the
// session closes, so asking about each throwaway file protects nothing. A
// security confirm, such as content that looks like a credential, still
// asks.
type ScratchWrites struct {
	Dir string // the scratch directory; "" approves nothing
}

// Name identifies the checker in the log.
func (ScratchWrites) Name() string { return "scratch" }

// Check approves an absolute write path that resolves inside Dir.
func (sw ScratchWrites) Check(_ context.Context, p *scheme.Prim, args []scheme.Value) Decision {
	raw, ok := WritePath(p, args)
	if !ok || sw.Dir == "" || !filepath.IsAbs(raw) || !(RepoPin{Root: sw.Dir}).inside(raw) {
		return Decision{Verdict: Allow}
	}
	return Decision{Verdict: Allow, Standing: true, Reason: "scratch directory " + sw.Dir}
}

// FolderWrites approves, as standing, every write: approval.writes =
// "allow", the default (ADR 35). It decides only the confirm a write
// raises for being irreversible. The pin, the denylist and a read-only
// mount still deny before it matters, and a security confirm (a protected
// path, content that looks like a credential) still asks, since a standing
// approval never waives one. The write's diff goes to the log, and its
// previous content is kept, so it can be undone.
type FolderWrites struct{}

// Name identifies the checker in the log.
func (FolderWrites) Name() string { return "folder-writes" }

// Check approves any write.
func (FolderWrites) Check(_ context.Context, p *scheme.Prim, args []scheme.Value) Decision {
	if _, ok := WritePath(p, args); !ok {
		return Decision{Verdict: Allow}
	}
	return Decision{Verdict: Allow, Standing: true, Reason: "writes in the folder go ahead (approval.writes)"}
}
