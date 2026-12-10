package guard

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fclaude/brote/scheme"
)

// pathArg is one path argument: Role "path", what the primitive acts on
// (and writes, when it is irreversible), or Role "source", a file it only
// reads, whatever else it does (a document it converts or sends).
type pathArg struct {
	raw    string
	source bool
}

// pathArgs yields every argument with Role "path" or "source".
func pathArgs(p *scheme.Prim, args []scheme.Value) []pathArg {
	var out []pathArg
	for i, pa := range p.Meta.Params {
		if (pa.Role == "path" || pa.Role == "source") && i < len(args) && args[i].Kind == scheme.KString {
			out = append(out, pathArg{raw: args[i].S, source: pa.Role == "source"})
		}
	}
	return out
}

// CommandArgs yields the command line of a primitive with Role "argv" parameters
// (a command string and a list of arguments).
func CommandArgs(p *scheme.Prim, args []scheme.Value) []string {
	var out []string
	for i, pa := range p.Meta.Params {
		if pa.Role != "argv" || i >= len(args) {
			continue
		}
		switch args[i].Kind {
		case scheme.KString:
			out = append(out, args[i].S)
		case scheme.KPair, scheme.KNil:
			items, _ := args[i].Slice()
			for _, it := range items {
				if it.Kind == scheme.KString {
					out = append(out, it.S)
				}
			}
		}
	}
	return out
}

// MetaPolicy applies the primitive's own declaration: irreversible actions
// need confirmation. Egress is decided by the E3 checker (guard.Egress),
// which owns the binding table — not here.
type MetaPolicy struct{}

func (MetaPolicy) Name() string { return "meta" }

func (MetaPolicy) Check(_ context.Context, p *scheme.Prim, _ []scheme.Value) Decision {
	if p.Meta.Irreversible {
		if p.Meta.ConfirmReason != "" {
			return Decision{Verdict: Confirm, Reason: p.Meta.ConfirmReason}
		}
		return Decision{Verdict: Confirm, Reason: p.Name + " is irreversible"}
	}
	return Decision{Verdict: Allow}
}

// RepoPin denies path arguments that resolve outside the repository root
// or outside the session's scratch directory when there is one. Symlinks are resolved so a link out of either does not escape the
// pin. Relative paths are always relative to the repository.
type RepoPin struct {
	Root    string // absolute, cleaned
	Scratch string // the session's scratch directory; "" for none
	// Temp is the system's /tmp, resolved, which a lean session nobody
	// approves may use as it uses the scratch directory (TempDir); "" for
	// none, the default.
	Temp string
	// Mounts are the workspace's folders outside the root (ADR 22 §1),
	// reached by absolute path. A read-only mount refuses every write.
	Mounts []Mount
	// Sandbox is sandbox mode (ADR 55): a run started with --sandbox
	// container declares the whole machine its disposable sandbox, so every
	// path is inside. The credential denylist, a checker of its own, still
	// refuses nodwyn's directories and credential files. False, the default,
	// pins paths as above.
	Sandbox bool
}

// Mount is a folder outside the root a workspace may use.
type Mount struct {
	Path  string // absolute, cleaned
	Write bool
}

func (RepoPin) Name() string { return "repo-pin" }

func (r RepoPin) Check(_ context.Context, p *scheme.Prim, args []scheme.Value) Decision {
	for _, a := range pathArgs(p, args) {
		raw := a.raw
		if !r.inside(raw) {
			where := "the repository " + r.Root
			if r.Scratch != "" {
				where += " and the scratch directory " + r.Scratch
			}
			if len(r.Mounts) > 0 {
				where += " and the workspace's mounted folders"
			}
			// Models write their throwaway scripts to /tmp by habit: on the
			// long-context benchmark 68 writes were refused so in 56 of
			// nodwyn's 107 attempts, though the prompts name $TMPDIR (ADR
			// 17, amended 2026-10-10). The refusal says where the file goes,
			// as the prompts write it.
			if r.Temp != "" {
				// The lean profile's model read the denial as a sandbox's wall
				// and checked $TMPDIR on its next call 15 times of 19, whatever
				// it said: say what was refused, and that nothing was done.
				return Decision{Verdict: Deny, Reason: "path " + raw + " is outside the repository, $TMPDIR and /tmp, so the call was refused and nothing was done"}
			}
			if r.Scratch != "" && filepath.IsAbs(raw) {
				where += "; a throwaway file goes in the scratch directory, written as $TMPDIR/" + filepath.Base(raw) + ", which is " + filepath.Join(r.Scratch, filepath.Base(raw))
			}
			return Decision{Verdict: Deny, Reason: "path " + raw + " is outside " + where}
		}
		// A source is only read, so a read-only mount may supply it even to
		// an irreversible primitive (a document exported elsewhere).
		if m := r.mountOf(raw); m != nil && !m.Write && p.Meta.Irreversible && !a.source {
			return Decision{Verdict: Deny, Reason: "path " + raw + " is in " + m.Path + ", which this workspace mounts read-only"}
		}
	}
	return Decision{Verdict: Allow}
}

// mountOf returns the mount raw resolves into — the innermost one, when
// mounts nest — or nil for the root, the scratch directory and anything else.
func (r RepoPin) mountOf(raw string) *Mount {
	if !filepath.IsAbs(raw) {
		return nil
	}
	resolved := resolveExisting(filepath.Clean(raw))
	if within(resolved, resolveExisting(r.Root)) {
		return nil
	}
	var best *Mount
	bestLen := -1
	for i := range r.Mounts {
		dir := resolveExisting(r.Mounts[i].Path)
		if within(resolved, dir) && len(dir) > bestLen {
			best, bestLen = &r.Mounts[i], len(dir)
		}
	}
	return best
}

// MountRel returns raw relative to the mount it is in, for rules judged
// within a folder (protected paths), and whether it is in one.
func (r RepoPin) MountRel(raw string) (string, bool) {
	m := r.mountOf(raw)
	if m == nil {
		return "", false
	}
	rel, err := filepath.Rel(resolveExisting(m.Path), resolveExisting(filepath.Clean(raw)))
	return rel, err == nil
}

// Resolve returns the absolute path for raw under the root, or "" if it
// escapes. Exported for the primitives, which must use the same rule.
func (r RepoPin) Resolve(raw string) string {
	abs := raw
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(r.Root, abs)
	}
	abs = filepath.Clean(abs)
	// Resolve symlinks on the longest existing prefix so a new file under a
	// linked directory is judged by where the link points.
	if r.Sandbox {
		return abs
	}
	resolved := resolveExisting(abs)
	if within(resolved, resolveExisting(r.Root)) {
		return abs
	}
	if r.Scratch != "" && filepath.IsAbs(raw) && within(resolved, resolveExisting(r.Scratch)) {
		return abs
	}
	if filepath.IsAbs(raw) && InTemp(r.Temp, r.Scratch, raw) {
		return abs
	}
	if filepath.IsAbs(raw) && r.mountOf(raw) != nil {
		return abs
	}
	return ""
}

// within reports whether path is dir or below it.
func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

func (r RepoPin) inside(raw string) bool { return r.Resolve(raw) != "" }

func resolveExisting(p string) string {
	cur := p
	var rest []string
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(rest) - 1; i >= 0; i-- {
				real = filepath.Join(real, rest[i])
			}
			return real
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = append(rest, filepath.Base(cur))
		cur = parent
	}
}

// PathDenylist denies path arguments that look like credential material,
// whatever their location. It is defence in depth that stays alongside L1.
type PathDenylist struct {
	Globs []string // matched against the base name, except of code (codeExtensions)
	Dirs  []string // absolute directories that are entirely off limits
	Root  string   // what relative paths are relative to (the repository)
	// Except are directories inside Dirs that are not off limits: the
	// session's scratch directory, which is in the system's temporary
	// directory and so outside Dirs, unless TMPDIR is set inside one of
	// them (nodwyn's data directory, say): then it is the one place there
	// the tools may use. Globs still apply in them.
	Except []string
}

// DefaultDenylist is the bootstrap list.
func DefaultDenylist() PathDenylist {
	home, _ := os.UserHomeDir()
	d := PathDenylist{Globs: []string{".env", ".env.*", "*.pem", "*.key", "id_*", "*.kdbx", "*.p12", "*.pfx", "*.jks", "credentials", "credentials.*", ".netrc", ".npmrc", ".pypirc"}}
	if home != "" {
		for _, sub := range []string{".ssh", ".aws", ".gnupg", ".config/nodwyn", ".local/share/nodwyn", ".config/nibb", ".local/share/nibb", ".config/gcloud", ".azure", ".kube"} {
			d.Dirs = append(d.Dirs, filepath.Join(home, sub))
		}
	}
	return d
}

func (PathDenylist) Name() string { return "path-denylist" }

func (d PathDenylist) Check(_ context.Context, p *scheme.Prim, args []scheme.Value) Decision {
	for _, a := range pathArgs(p, args) {
		if reason := d.Denies(a.raw); reason != "" {
			return Decision{Verdict: Deny, Reason: reason}
		}
	}
	return Decision{Verdict: Allow}
}

// codeExtensions mark a file as source or documentation. A name glob says
// what a credential file is called, and code is called that too:
// credentials.go, credentials.js and id_map.py are code about credentials,
// not credentials, and a task about credentials has to read and change
// them. Refusing them only sent the model to the shell, which reads them
// anyway. A dotfile is not code here (.env.js, .eslintrc.js: configuration
// that may hold a key). Their contents still pass ingress redaction (ADR
// 25), and the protected directories still apply to them.
var codeExtensions = map[string]bool{
	".go": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
	".vue": true, ".svelte": true, ".py": true, ".rb": true, ".php": true, ".java": true, ".kt": true,
	".scala": true, ".rs": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".hpp": true,
	".cs": true, ".swift": true, ".m": true, ".dart": true, ".lua": true, ".pl": true, ".ex": true,
	".exs": true, ".erl": true, ".hs": true, ".ml": true, ".clj": true, ".scm": true, ".el": true,
	".css": true, ".scss": true, ".html": true, ".md": true, ".rst": true, ".tex": true,
}

// Denies returns why raw is credential material, or "" when it is not. A
// primitive that reaches files its arguments do not name (the images a
// document refers to) asks it about each one.
func (d PathDenylist) Denies(raw string) string {
	// Relative paths are the repository's, as the pin reads them, and
	// links are followed: a file may not be reached by another name, so a
	// link called notes.png that points at .env is .env.
	abs := raw
	if !filepath.IsAbs(abs) && d.Root != "" {
		abs = filepath.Join(d.Root, abs)
	}
	abs, _ = filepath.Abs(abs)
	real := resolveExisting(abs)
	for _, name := range []string{filepath.Base(raw), filepath.Base(real)} {
		if g := d.credentialName(name); g != "" {
			return "path " + raw + " matches the credential-file denylist (" + g + ")"
		}
	}
	if dir := d.dirOf(abs, real); dir != "" {
		return "path " + raw + " is under the protected directory " + dir
	}
	return ""
}

// dirOf returns the protected directory abs, absolute and cleaned, is in,
// as written or as real, its links resolved, or "" for none or for one of
// Except.
func (d PathDenylist) dirOf(abs, real string) string {
	for _, ex := range d.Except {
		if ex != "" && within(abs, ex) && within(real, resolveExisting(ex)) {
			return ""
		}
	}
	for _, dir := range d.Dirs {
		if within(abs, dir) || within(real, resolveExisting(dir)) {
			return dir
		}
	}
	return ""
}

// credentialName returns the glob a file name matches, or "". Case is
// ignored, as macOS's file system ignores it (IsProtected): .ENV opens .env.
func (d PathDenylist) credentialName(base string) string {
	base = strings.ToLower(base)
	if !strings.HasPrefix(base, ".") && codeExtensions[filepath.Ext(base)] {
		return ""
	}
	for _, g := range d.Globs {
		if ok, _ := filepath.Match(strings.ToLower(g), base); ok {
			return g
		}
	}
	return ""
}

// TempDir is the system's /tmp with its links resolved (/private/tmp on
// macOS), or "" when there is none: the directory a lean session nobody
// approves may write to and read from as it does its scratch directory. Its
// model wrote throwaway scripts to /tmp in 10 to 22% of sessions, each refusal
// cost 2.2 calls, and the files never reach the repository's diff (ADR 32,
// amended 2026-10-17).
func TempDir() string {
	real, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		return ""
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return ""
	}
	return real
}

// InTemp reports whether path, absolute and without a parent component, lies
// in temp (TempDir) once its links are resolved, and is neither another
// session's scratch directory nor a file named as a credential is (the
// denylist's names, DefaultDenylist). scratch is the session's own scratch
// directory, which may be in temp. "" for temp allows nothing.
func InTemp(temp, scratch, path string) bool {
	if temp == "" || !filepath.IsAbs(path) || slices.Contains(strings.Split(path, string(filepath.Separator)), "..") {
		return false
	}
	resolved := resolveExisting(filepath.Clean(path))
	if !within(resolved, temp) {
		return false
	}
	if scratch != "" && within(resolved, resolveExisting(scratch)) {
		return true
	}
	rel, err := filepath.Rel(temp, resolved)
	if err != nil {
		return false
	}
	if first := strings.Split(rel, string(filepath.Separator))[0]; strings.HasPrefix(first, "nodwyn-scratch-") {
		return false
	}
	return DefaultDenylist().credentialName(filepath.Base(resolved)) == "" && DefaultDenylist().credentialName(filepath.Base(path)) == ""
}
