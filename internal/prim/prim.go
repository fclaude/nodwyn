// Package prim holds the host primitives: the Go handlers through which
// Scheme — and therefore the model — touches the filesystem and processes.
// Every one is registered with metadata the guard reads (ADR 4). Egress
// handlers use shared host services for credentials and transport.
package prim

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/guard"
	nlog "github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/redact"
	"github.com/fclaude/nodwyn/internal/sandbox"
)

// Options configure the host primitives.
type Options struct {
	Root      string // repository root; every path is pinned under it
	Scratch   string // the session's scratch directory, outside Root; "" for none
	NotesFile string // this repository\'s notes kept across sessions, outside Root; "" for none
	// UserInstructions is the person's own instructions for every session,
	// AGENTS.md in nodwyn's configuration directory, which no repository
	// and no model can write; "" for none.
	UserInstructions string
	// Workspace (ADR 22): the folders outside Root it may use, and the
	// version store that keeps a file's previous content before a write where
	// git is not the undo.
	Mounts   []guard.Mount
	Versions *Versions
	// Worktree is the git worktree Root is, when the session was given one
	// of its own (ADR 34); nil otherwise.
	Worktree *Worktree
	// RecordLanding keeps the rebased range even when the push fails.
	RecordLanding func(nlog.Landing) error
	// LastLanding returns the most recent publication receipt for this task.
	LastLanding  func() nlog.Landing
	MaxReadBytes int64 // fs-read refuses larger files, unless it reads a line range
	// MaxRangeBytes caps what a ranged fs-read returns: whole lines up to
	// this many bytes, so the window never cuts a ranged read (the core
	// sets it from window.max_result_tokens).
	MaxRangeBytes int
	// RangeBytes, when set, is that cap as it is now: the window's cap on
	// a result grows with the model's context, which is known only once
	// the session has sized its window, and changes with the model.
	RangeBytes   func() int
	MaxOutput    int           // shell-exec truncates stdout/stderr beyond this
	ShellTimeout time.Duration // per shell-exec cap
	EnvAllow     []string      // environment variables children may see
	// Procs holds the session's background processes (shell-start and the
	// rest); nil offers none, as in nodwyn repl.
	Procs *Procs
	// Terms holds the session's terminals (term-open and the rest,
	// ADR 48); nil offers none, as in nodwyn repl. A session has them
	// (ADR 48, amended 2026-12-19).
	Terms *Terms
	// Keeper keeps the changes as they stood at a passing test run, for a
	// turn that a hard limit stops (keep.go); nil keeps nothing.
	Keeper *Keeper
	// IndexDir is where the project's repository index lives, in nodwyn's
	// data directory and shared by the project's sessions (ADR 50); ""
	// keeps none, and offers no index-update. IndexRecord records the
	// summary of each build or refresh (index.update).
	IndexDir    string
	IndexRecord func(nlog.IndexUpdate)
	// NameTask names the session (the name-task tool, ADR 39, amended
	// 2026-10-23): it returns what the tool answers, or an error when the
	// name is not usable. nil offers no such tool, as in every session the
	// daemon did not open.
	NameTask func(title string) (string, error)
	// Conversation is index-search's scopes the core keeps (ADR 50): scope
	// "conversation", the session's own, and "earlier", the project's other
	// tasks; nil for none.
	Conversation func(ctx context.Context, scope, query string, limit int) (string, error)

	// Lean is the lean profile's tool surface (ADR 32, amended 2026-10-17):
	// the scheme tool, index-grep's search of source files alone in a tree too large to search whole, and
	// the count of lines an edit added and removed. The full profile's tools
	// are the ones they were before.
	Lean bool
	// Temp is the system's /tmp (guard.TempDir), which a lean session nobody
	// approves may use as it uses Scratch, and where a path outside both is
	// refused outright (ADR 32, amended 2026-10-17); "" for none. The core
	// sets it.
	Temp string
	// Box is the session's work box (ADR 65): every program the model's
	// work starts (shell-exec, shell-start, term-open, check-without,
	// test-before) runs in it, and none of them asks. nil runs them as
	// nodwyn's own children, which only a session with the box turned off
	// does (sandbox mode, [box] mode = "off", nodwyn repl, tests). NoBox,
	// when set, says why a session that should have a box has none, and
	// every such program refuses with it: no box, no commands.
	Box   *sandbox.Box
	NoBox error
	// Sandbox is sandbox mode (ADR 55), which only a run started with
	// --sandbox container is in: the machine is the session's disposable
	// sandbox. The pin then allows any path but the denylist's, of the
	// protected paths only nodwyn's folder needs a person, and what a
	// shell-exec command leaves
	// running in the background keeps running after it returns.
	Sandbox bool

	// P3 egress (all optional; nil disables the egress primitives — bootstrap
	// has none). The guard's E3 checker enforces the binding table before any
	// of these handlers run; the handlers only do the work the guard allowed.
	// The core implements CredentialStore: it owns the keychain, the masked
	// input, and the log.
	Credentials CredentialStore
	// Configured policy paths; only named policy operations can access them.
	BindingsPath string
	// Private are nodwyn's own configuration and data directories as the
	// session resolved them (XDG overrides included); the denylist refuses
	// them to every path argument, like the default places it names.
	Private []string
	// StaysLocal, when set, is whether the task may send nothing off this
	// computer now (ADR 71): git-land then lands on the local branch alone.
	StaysLocal func() bool
	// Judge is optional: nil disables its primitives. The host owns
	// credential injection, redaction, transport and recording; settings are
	// ordinary data. JudgeConfig is the judge the task starts with, which
	// sets the primitives' egress metadata and whether the model is offered
	// them (Tools); each call asks Judge for the judge the task has then
	// (ADR 47).
	// Seeds are folders outside the workspace the work box reads and never
	// writes (sandbox.Box.Seeds): the file tools may read them, not write
	// them, so a read the shell may make is not refused to fs-read.
	Seeds       []string
	Judge       JudgeClient
	JudgeConfig JudgeOptions
	// Held offers the held store's tools with the judge's
	// ([experimental] held, ADR 66).
	Held bool

	// Documents (W5). Pandoc is the program doc-export runs for
	// what it does not write itself; "" finds pandoc on PATH. Docs is optional: nil offers no google-doc-upload,
	// which also needs DocsConfig.GoogleClass. The core is the DocsClient.
	Pandoc string
	// Tesseract is the program that reads a scan's pages (ADR 70); "" finds
	// tesseract on PATH.
	Tesseract  string
	Docs       DocsClient
	DocsConfig DocsOptions
}

// DefaultOptions returns the bootstrap defaults for a repository root.
func DefaultOptions(root string) Options {
	abs, err := filepath.Abs(root)
	if err != nil {
		abs = root
	}
	return Options{
		Root:          filepath.Clean(abs),
		MaxReadBytes:  1 << 20,
		MaxRangeBytes: 3*3072 - 256,
		MaxOutput:     256 << 10,
		ShellTimeout:  10 * time.Minute,
		EnvAllow:      []string{"PATH", "HOME", "GOPATH", "GOCACHE", "GOFLAGS", "GOMODCACHE", "GOTOOLCHAIN", "TERM", "LANG", "LC_ALL", "TMPDIR", "USER", "SHELL"},
	}
}

// Register adds the host primitives to in. When o.Credentials is set (P3) the
// egress primitives — http-request, credential-register — are registered
// too; they are guarded by the E3 checker before they run.
func Register(in *scheme.Interp, o Options) error {
	if o.Root == "" {
		return os.ErrInvalid
	}
	pin := guard.RepoPin{Root: o.Root, Scratch: o.Scratch, Mounts: o.pinMounts(), Temp: o.Temp, Sandbox: o.Sandbox}
	prims := []*scheme.Prim{fsRead(o, pin), fsWrite(o, pin), fsEdit(o, pin), fsList(o, pin), indexGrep(o, pin), fsFind(o, pin), shellExec(o), docExport(o, pin)}
	if o.Lean {
		// The lean profile's additions to the tools (ADR 32, amended
		// 2026-10-17), offered to a control model only when lean-tools names
		// them: a full session's catalogue is the one it always had.
		prims = append(prims, schemeTool())
	}
	prims = append(prims, indexPrims(o, pin)...)
	if isGitWorkTree(o.Root) {
		prims = append(prims, gitPrims(o, pin)...)
		if o.Worktree != nil {
			prims = append(prims, gitLand(o))
		}
	}
	if o.Procs != nil {
		prims = append(prims, procPrims(o, o.Procs)...)
	}
	if o.Terms != nil {
		prims = append(prims, termPrims(o, o.Terms)...)
	}
	if o.Box != nil {
		prims = append(prims, shellPS(o))
	}
	for _, p := range prims {
		if err := in.Register(p); err != nil {
			return err
		}
	}
	if o.NameTask != nil {
		if err := in.Register(nameTask(o)); err != nil {
			return err
		}
	}
	for _, p := range []*scheme.Prim{policyRead(o), policyWrite(o), credential(o.Credentials), scratchDir(o), shellCommandsPrim(), repository(o), workspace(o), worktree(o), projectNotes(o), projectNotesSave(o), projectInstructions(o), userInstructions(o), keepPassing(o)} {
		if err := in.Register(p); err != nil {
			return err
		}
	}
	if o.Credentials != nil {
		for _, p := range []*scheme.Prim{httpRequest(o.Credentials), credentialRegister(o.Credentials)} {
			if err := in.Register(p); err != nil {
				return err
			}
		}
	}
	if o.Judge != nil {
		// The held store (ADR 66) is the session's, kept while its
		// interpreter is.
		prims := []*scheme.Prim{judgeYesNo(o.JudgeConfig, o.Judge), judgeScore(o.JudgeConfig, o.Judge), judgeChoice(o.JudgeConfig, o.Judge), judgeAvailable(o.Judge)}
		if o.Held {
			prims = append(prims, heldPrims(o, &heldStore{})...)
		}
		for _, p := range prims {
			if err := in.Register(p); err != nil {
				return err
			}
		}
	}
	if o.Docs != nil && o.DocsConfig.GoogleClass != "" {
		if err := in.Register(googleDocUpload(o.DocsConfig, o.Docs, pin)); err != nil {
			return err
		}
	}
	return nil
}

// Checkers returns the guard checkers the host primitives rely on, in the
// order they should run: the envelope (metadata policy, repository pin, path
// denylist) and the write preview. extra carries the phase-specific
// checkers — the E3 egress checker from P3 — appended after the core ones. A
// command's line is not read: in the work box it reaches only what the box
// lets it, and with the box off every command is asked about (ADR 65,
// amended 2026-12-10).
func Checkers(o Options, extra ...guard.Checker) []guard.Checker {
	var meta, preview guard.Checker = guard.MetaPolicy{}, WritePreview{}
	if o.Box != nil {
		// The work box contains what a command does (ADR 65): that it is
		// irreversible, and the preview a browser action asks with, are
		// recorded and ask nothing.
		meta, preview = guard.Boxed{Checker: meta, Prims: BoxedPrims}, guard.Boxed{Checker: preview, Prims: BoxedPrims}
	}
	cs := []guard.Checker{
		meta,
		guard.RepoPin{Root: o.Root, Scratch: o.Scratch, Mounts: o.pinMounts(), Temp: o.Temp, Sandbox: o.Sandbox},
		denylist(o),
		guard.ProtectedPaths{Root: o.Root, Mounts: o.Mounts, Sandbox: o.Sandbox, Box: o.Box != nil},
		guard.ScratchWrites{Dir: o.Scratch},
		preview,
	}
	cs = append(cs, extra...)
	return cs
}

// BoxedPrims are the primitives the session's work box contains (ADR 65):
// a program in it, started, typed into, read or stopped, and the task's
// browser acting on a page. In a session with a box, what the guard would
// ask about them is recorded and not asked.
var BoxedPrims = map[string]bool{
	"shell-exec": true, "shell-start": true, "shell-send": true, "shell-read": true, "shell-stop": true, "shell-ps": true,
	"term-open": true, "term-type": true, "term-keys": true, "term-screen": true, "term-wait": true, "term-close": true,
	"check-without": true, "test-before": true,
	// The task's browser's actions (ADR 62): its profile holds no login, and
	// the box's proxy keeps it to the hosts allowed.
	"browser-click": true, "browser-type": true, "browser-press": true, "browser-select": true, "browser-upload": true,
}

// denylist is the credential denylist for a session in o.Root. It adds
// nodwyn's own directories where the session found them to the default
// places. The scratch directory is in the system's temporary directory,
// outside the directories the list protects; should TMPDIR put that inside
// one of them, it is the one place there the session's tools may use.
func denylist(o Options) guard.PathDenylist {
	d := guard.DefaultDenylist()
	d.Root = o.Root
	for _, dir := range o.Private {
		if filepath.IsAbs(dir) && !slices.Contains(d.Dirs, filepath.Clean(dir)) {
			d.Dirs = append(d.Dirs, filepath.Clean(dir))
		}
	}
	if o.Scratch != "" {
		d.Except = []string{o.Scratch}
	}
	return d
}

// scratchDir builds (scratch-dir): the session's scratch directory, for a
// prompt or a strategy to name. Files there are outside the repository, so
// they never reach its diff, and the directory is removed when the session
// closes.
func scratchDir(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "scratch-dir",
		Meta: scheme.Meta{
			Doc:    "The session's scratch directory: outside the repository, writable without prompts, removed when the session closes; #f when there is none.",
			Hidden: true,
		},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			if o.Scratch == "" {
				return scheme.False, nil
			}
			return scheme.Str(o.Scratch), nil
		},
	}
}

// shellCommandsPrim builds (shell-commands cmd args): the simple commands a
// command line runs (guard.ShellCommands), for the evidence loop to match a
// report's citations against.
func shellCommandsPrim() *scheme.Prim {
	return &scheme.Prim{
		Name: "shell-commands",
		Meta: scheme.Meta{
			Doc: "The simple commands a command line runs, each as its words from the program on joined by spaces: a shell's -c line read as the shell reads it (a here-document's body, a quoted pattern and a redirection's target are no command; a substitution's commands are left out), anything else as one command. () for a line that does not parse.",
			Params: []scheme.Param{
				{Name: "cmd", Type: "string", Doc: "the program"},
				{Name: "args", Type: "list", Doc: "its arguments"},
			},
			Hidden: true,
		},
		Handler: func(c *scheme.Call) (scheme.Value, error) {
			name, err := c.String(0)
			if err != nil {
				return scheme.Value{}, err
			}
			items, err := c.List(1)
			if err != nil {
				return scheme.Value{}, err
			}
			argv := []string{name}
			for _, it := range items {
				if it.Kind != scheme.KString {
					return scheme.Value{}, errors.New("args must be a list of strings")
				}
				argv = append(argv, it.S)
			}
			cmds := guard.ShellCommands(argv)
			out := make([]scheme.Value, len(cmds))
			for i, s := range cmds {
				out[i] = scheme.Str(s)
			}
			return scheme.List(out...), nil
		},
	}
}

// repository builds (repository): the repository's root, for a prompt or a
// strategy to name.
func repository(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "repository",
		Meta: scheme.Meta{Doc: "The repository's root directory: every relative path is relative to it.", Hidden: true},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			return scheme.Str(o.Root), nil
		},
	}
}

// workspace builds (workspace): the workspace's mounted folders, as an
// alist: (("mounts" (("path" . P) ("access" . A)) …)).
func workspace(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "workspace",
		Meta: scheme.Meta{Doc: "The folders outside this workspace it may use.", Hidden: true},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			var mounts []scheme.Value
			for _, m := range o.Mounts {
				access := "read"
				if m.Write {
					access = "write"
				}
				mounts = append(mounts, scheme.List(scheme.Cons(scheme.Str("path"), scheme.Str(m.Path)), scheme.Cons(scheme.Str("access"), scheme.Str(access))))
			}
			return scheme.List(scheme.Cons(scheme.Str("mounts"), scheme.List(mounts...))), nil
		},
	}
}

// Worktree is a session's own git worktree (ADR 34): Root is a linked
// worktree of Repository on Branch, made from Base at BaseCommit.
type Worktree struct{ Repository, Branch, Base, BaseCommit string }

// worktree builds (worktree): #f, or the session's worktree as an alist, for
// a prompt or a strategy to say where the work goes.
func worktree(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "worktree",
		Meta: scheme.Meta{Doc: "The git worktree made for this session: its repository, branch, base branch and base commit; #f when the session works in the folder itself.", Hidden: true},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			w := o.Worktree
			if w == nil {
				return scheme.False, nil
			}
			return scheme.List(
				scheme.Cons(scheme.Str("repository"), scheme.Str(w.Repository)),
				scheme.Cons(scheme.Str("branch"), scheme.Str(w.Branch)),
				scheme.Cons(scheme.Str("base"), scheme.Str(w.Base)),
				scheme.Cons(scheme.Str("base-commit"), scheme.Str(w.BaseCommit)),
			), nil
		},
	}
}

// maxProjectNotes caps a repository's notes: they ride in every session's
// system prompt.
const maxProjectNotes = 8 << 10

// projectNotes builds (project-notes): this repository's notes kept across
// sessions, "" when there are none. They live beside nodwyn's data, not in
// the repository, so they never reach its diff.
func projectNotes(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "project-notes",
		Meta: scheme.Meta{Doc: "This repository's notes kept across sessions (how tests run, where things are, runbooks), \"\" when there are none.", Hidden: true},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			if o.NotesFile == "" {
				return scheme.Str(""), nil
			}
			b, err := os.ReadFile(o.NotesFile)
			if errors.Is(err, os.ErrNotExist) {
				return scheme.Str(""), nil
			}
			if err != nil {
				return scheme.Value{}, err
			}
			return scheme.Str(string(b)), nil
		},
	}
}

// instructionFiles are the names a repository's instructions for coding
// agents go by, in the order they are looked for: AGENTS.md, as the
// convention spells it, then in lower case, then CLAUDE.md, which a
// repository written for Claude Code keeps instead (2026-12-19).
var instructionFiles = []string{"AGENTS.md", "agents.md", "CLAUDE.md"}

// maxNestedInstructions is how many folders below the root with an
// AGENTS.md of their own the instructions name, and nestedDepth how deep
// they are looked for.
const (
	maxNestedInstructions = 20
	nestedDepth           = 4
)

// maxProjectInstructions caps what of AGENTS.md rides in every session's
// system prompt; the rest stays in the file for fs-read.
const maxProjectInstructions = 32 << 10

// projectInstructions builds (project-instructions): the repository's
// AGENTS.md, its instructions for coding agents, "" when it has none. The
// file is the repository's, so it may be anything a clone brought: it is
// read only as a regular file inside the root after links are followed and
// past the credential denylist under both names, a link to a key elsewhere
// reads as no file, and secrets in it are redacted, since the text goes to
// the model with every request.
func projectInstructions(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "project-instructions",
		Meta: scheme.Meta{Doc: "The repository's AGENTS.md, its instructions for coding agents (at most 32 KiB; secrets are redacted), \"\" when it has none.", Hidden: true},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			if o.Root == "" {
				return scheme.Str(""), nil
			}
			pin, deny := guard.RepoPin{Root: o.Root}, denylist(o)
			for _, name := range instructionFiles {
				path := filepath.Join(o.Root, name)
				real, err := filepath.EvalSymlinks(path)
				if err != nil {
					continue
				}
				st, err := os.Stat(real)
				if err != nil || !st.Mode().IsRegular() || pin.Resolve(path) == "" || deny.Denies(path) != "" || deny.Denies(real) != "" {
					continue
				}
				b, err := os.ReadFile(real)
				if err != nil {
					return scheme.Value{}, err
				}
				text := strings.ToValidUTF8(string(b), "")
				if len(text) > maxProjectInstructions {
					cut := strings.LastIndexByte(text[:maxProjectInstructions], '\n')
					if cut < 0 {
						cut = maxProjectInstructions
					}
					text = strings.ToValidUTF8(text[:cut], "") + "\n[" + name + " is longer: read the rest with fs-read]"
				}
				if name == "CLAUDE.md" {
					text = "(The repository keeps these in CLAUDE.md.)\n" + text
				}
				return scheme.Str(redact.Redact(text+nestedInstructions(o), nil).Text), nil
			}
			return scheme.Str(redact.Redact(strings.TrimPrefix(nestedInstructions(o), "\n\n"), nil).Text), nil
		},
	}
}

// nestedInstructions names the folders below the root that have an
// AGENTS.md of their own, for the model to read before it changes files in
// one (ADR 36, amended 2026-12-19): their text is not carried, since a
// monorepo may have dozens and most tasks touch one. It looks nestedDepth
// folders deep, past hidden folders and the usual vendored trees, names at
// most maxNestedInstructions, and leaves out what the pin or the denylist
// refuses; "" when there are none.
func nestedInstructions(o Options) string {
	pin, deny := guard.RepoPin{Root: o.Root}, denylist(o)
	var found []string
	skip := map[string]bool{"node_modules": true, "vendor": true, "third_party": true, "dist": true, "build": true, "target": true}
	_ = filepath.WalkDir(o.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || len(found) >= maxNestedInstructions {
			return filepath.SkipDir
		}
		rel, _ := filepath.Rel(o.Root, path)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || skip[d.Name()] || strings.Count(rel, string(filepath.Separator)) >= nestedDepth) {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == d.Name() || d.Name() != "AGENTS.md" || !d.Type().IsRegular() || pin.Resolve(path) == "" || deny.Denies(path) != "" {
			return nil
		}
		found = append(found, filepath.ToSlash(rel))
		return nil
	})
	if len(found) == 0 {
		return ""
	}
	return "\n\nFolders below the root have instructions of their own: read the one for a folder before you change files in it: " + strings.Join(found, ", ") + "."
}

// userInstructions builds (user-instructions): the person's own
// instructions for every session, AGENTS.md in nodwyn's configuration
// directory (ADR 36, amended 2026-12-19), "" when there is none. The file
// is the person's, in a directory no repository and no model can write, so
// it is read as it is, but capped and redacted as the repository's is,
// since it goes to the model with every request.
func userInstructions(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "user-instructions",
		Meta: scheme.Meta{Doc: "The person's own instructions for every session, AGENTS.md in nodwyn's configuration directory (at most 32 KiB; secrets are redacted), \"\" when there is none.", Hidden: true},
		Handler: func(*scheme.Call) (scheme.Value, error) {
			if o.UserInstructions == "" {
				return scheme.Str(""), nil
			}
			b, err := os.ReadFile(o.UserInstructions)
			if errors.Is(err, fs.ErrNotExist) {
				return scheme.Str(""), nil
			}
			if err != nil {
				return scheme.Value{}, err
			}
			text := strings.ToValidUTF8(string(b), "")
			if len(text) > maxProjectInstructions {
				text = strings.ToValidUTF8(text[:maxProjectInstructions], "") + "\n[your AGENTS.md is longer: only its start is read]"
			}
			return scheme.Str(redact.Redact(text, nil).Text), nil
		},
	}
}

// projectNotesSave builds (project-notes-save text): replace this
// repository's notes. Secrets are redacted before they are written, and the
// notes are capped, since later sessions read them as part of their prompt.
// It is a tool the model calls: the system prompt calls the notes the
// agent's own, and until 2026-10-05 only a person could write them from the
// console, so no model ever did (the local session logs of 2026-09-30 to
// 10-05 hold no call, and no repository had notes; session
// 20261005T170658Z-fe9ea317) (ADR 32, amended 2026-10-05).
func projectNotesSave(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "project-notes-save",
		Meta: scheme.Meta{
			Doc:     "Replace this repository's notes, which every later session here is shown with its instructions: how its tests run, setup steps, traps you fell into, where things are that are hard to find. Write the notes you were shown, kept where still true, plus a line or two of what you learned; not what the code or its documentation already says, and never a secret: a save that looks like one needs the person's approval. At most 8 KiB. They live beside nodwyn's data, never in the repository.",
			Params:  []scheme.Param{{Name: "text", Type: "string", Doc: "the whole notes, as later sessions should read them", Role: "payload"}},
			Host:    true,
			Audited: true,
		},
		Handler: func(c *scheme.Call) (scheme.Value, error) {
			if o.NotesFile == "" {
				return scheme.Value{}, errors.New("this session keeps no project notes (no data directory)")
			}
			text, err := c.String(0)
			if err != nil {
				return scheme.Value{}, err
			}
			text = redact.Redact(text, nil).Text
			if len(text) > maxProjectNotes {
				return scheme.Value{}, fmt.Errorf("project notes are %d bytes; at most %d: keep what later sessions need", len(text), maxProjectNotes)
			}
			if err := os.MkdirAll(filepath.Dir(o.NotesFile), 0o700); err != nil {
				return scheme.Value{}, err
			}
			tmp, err := os.CreateTemp(filepath.Dir(o.NotesFile), ".notes-*")
			if err != nil {
				return scheme.Value{}, err
			}
			_, werr := tmp.WriteString(text)
			cerr := tmp.Close()
			if werr != nil || cerr != nil {
				os.Remove(tmp.Name())
				return scheme.Value{}, errors.Join(werr, cerr)
			}
			if err := os.Rename(tmp.Name(), o.NotesFile); err != nil {
				os.Remove(tmp.Name())
				return scheme.Value{}, err
			}
			return scheme.Void, nil
		},
	}
}

// nameTask builds (name-task title): the model names the task from its first
// request, for the list a person reads their tasks in. The core decides
// whether the task may still be named and records the name as the model's;
// the call is the model's own words and moves nothing outside the session's
// log.
func nameTask(o Options) *scheme.Prim {
	return &scheme.Prim{
		Name: "name-task",
		Meta: scheme.Meta{
			Doc:    "Name this task for the list its person reads their tasks in: three to seven words saying what the request asks, with no quotes, no full stop and none of the request's own wording about how it is asked. Call it once, in your first reply, together with your first step. It answers that the task has a name already when a person or an earlier call gave one, and then it changes nothing.",
			Params: []scheme.Param{{Name: "title", Type: "string", Doc: "the task's name, three to seven words"}},
			Host:   true,
		},
		Handler: func(c *scheme.Call) (scheme.Value, error) {
			title, err := c.String(0)
			if err != nil {
				return scheme.Value{}, err
			}
			answer, err := o.NameTask(title)
			if err != nil {
				return scheme.Value{}, err
			}
			return scheme.Str(answer), nil
		},
	}
}

// pinMounts are the folders outside the root the pin lets the tools reach:
// the workspace's own, and the box's seeds, read-only.
func (o Options) pinMounts() []guard.Mount {
	mounts := append([]guard.Mount(nil), o.Mounts...)
	for _, seed := range o.Seeds {
		mounts = append(mounts, guard.Mount{Path: seed})
	}
	return mounts
}
