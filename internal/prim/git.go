package prim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/fclaude/brote/scheme"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/turnkeep"
)

// gitTimeout bounds one git-status or git-diff.
const gitTimeout = 30 * time.Second

// gitPrims are the read-only git tools, offered when the root is a git work
// tree: what changed, without a command to approve. They run git with fixed
// arguments only, and switch off everything in git that runs another
// program (external diff drivers, text conversion filters, the file system
// monitor, the pager), so reading a diff never executes repository or user
// configuration. A diff leaves out the files fs-read refuses; the status
// names every file, since a name is no secret and what changed must show:
// the evidence loop reads it to know whether the turn changed anything.
func gitPrims(o Options, pin guard.RepoPin) []*scheme.Prim {
	return []*scheme.Prim{
		gitContentState(o),
		{
			Name: "git-status",
			Meta: scheme.Meta{
				Doc:  "Show the git working tree status: the branch, and each changed, staged or untracked file (short format). Read-only; needs no approval.",
				Host: true, TaintSource: scheme.TagFile,
			},
			Handler: func(c *scheme.Call) (scheme.Value, error) {
				out, err := runGit(c.Ctx, o, "status", "--short", "--branch", "--untracked-files=normal", "--", ".")
				if err != nil {
					return scheme.Value{}, err
				}
				return scheme.Str(out), nil
			},
		},
		{
			Name: "git-diff",
			Meta: scheme.Meta{
				Doc: "Show the uncommitted changes as a unified diff: the working tree against the index, or with staged the index against the last commit; with against, the working tree (or with staged, the index) against that commit or branch instead, committed changes included. Untracked files are not in a diff: git-status lists them. Read-only; needs no approval.",
				Params: []scheme.Param{
					{Name: "path", Type: "string", Doc: "a file or directory to limit the diff to; \".\" for the whole repository", Role: "path", Optional: true},
					{Name: "staged", Type: "boolean", Doc: "true for the staged changes (git diff --cached)", Optional: true},
					{Name: "against", Type: "string", Doc: "a commit or branch to compare with instead of the last commit, such as the base a worktree started from: what changed since, committed or not", Optional: true},
				},
				Host: true, TaintSource: scheme.TagFile,
			},
			Handler: func(c *scheme.Call) (scheme.Value, error) {
				rel := "."
				if len(c.Args) > 0 {
					path, err := resolve(pin, c, 0)
					if err != nil {
						return scheme.Value{}, err
					}
					if rel, err = filepath.Rel(o.Root, path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
						return scheme.Value{}, fmt.Errorf("git-diff: %s is not in the repository", c.Args[0].S)
					}
				}
				// --no-renames: a renamed file is its two paths, so a refused one is named
				// and left out; with rename detection, --name-only named only the new
				// path and the diff printed the refused file's old lines.
				args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames"}
				if len(c.Args) > 1 {
					if c.Args[1].Kind != scheme.KBool {
						return scheme.Value{}, errors.New("git-diff: staged must be true or false")
					}
					if c.Args[1].IsTrue() {
						args = append(args, "--cached")
					}
				}
				if len(c.Args) > 2 && !(c.Args[2].Kind == scheme.KString && c.Args[2].S == "") && !scheme.Equal(c.Args[2], scheme.False) {
					if c.Args[2].Kind != scheme.KString || !revision.MatchString(c.Args[2].S) {
						return scheme.Value{}, fmt.Errorf("git-diff: against must be a commit or branch name, got %s", scheme.Write(c.Args[2]))
					}
					// Never an option: git would read --output=FILE as one
					// and write the file.
					args = append(args, "--end-of-options", c.Args[2].S)
				}
				args = append(args, "--", filepath.ToSlash(rel))
				hidden, err := deniedChanges(c.Ctx, o, args)
				if err != nil {
					return scheme.Value{}, err
				}
				out, err := runGit(c.Ctx, o, append(args, hidden...)...)
				if err != nil {
					return scheme.Value{}, err
				}
				if out == "" {
					out = "(no changes)"
				}
				return scheme.Str(out), nil
			},
		},
		{
			Name: "git-head",
			Meta: scheme.Meta{
				Doc:  "The commit HEAD names now, as its full hash; #f before the first commit. A strategy measures a turn's change against the commit it started on, so a commit made in the turn moves nothing out of it.",
				Host: true, Hidden: true,
			},
			Handler: func(c *scheme.Call) (scheme.Value, error) {
				out, err := runGit(c.Ctx, o, "rev-parse", "--verify", "--quiet", "HEAD")
				if err != nil || strings.TrimSpace(out) == "" {
					return scheme.False, nil
				}
				return scheme.Str(strings.TrimSpace(out)), nil
			},
		},
	}
}

// revision is what git-diff takes to compare with: a hash, a branch or a
// tag, with git's ~, ^ and @{} suffixes; never anything that starts like an
// option.
var revision = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/~^@{}-]*$`)

// deniedChanges are pathspecs that leave out of the diff diffArgs asks
// for (its arguments from "diff" on) each changed file fs-read refuses, as
// the session's denylist judges it: the files are named by git and
// excluded by their exact names.
func deniedChanges(ctx context.Context, o Options, diffArgs []string) ([]string, error) {
	names, err := runGit(ctx, o, append([]string{diffArgs[0], "--name-only", "-z"}, diffArgs[1:]...)...)
	if err != nil {
		return nil, err
	}
	deny := denylist(o)
	var out []string
	for _, name := range strings.Split(names, "\x00") {
		if name != "" && deny.Denies(name) != "" {
			out = append(out, ":(top,exclude,literal)"+name)
		}
	}
	return out, nil
}

// Change is one file a session's worktree differs in from its base commit:
// Status is "A" (added or untracked), "M" or "D", and Diff is the unified
// diff of the file, or a note in parentheses when there is nothing to show
// as lines (a binary file, a link, a file too large to show).
type Change struct {
	Uncommitted bool   `json:"uncommitted,omitempty"`
	Path        string `json:"path"`
	Status      string `json:"status"`
	Diff        string `json:"diff"`
}

// The notes a Change's Diff holds in place of a diff.
const (
	noteTooLarge   = "(diff too large to show)"
	noteBinary     = "(binary file)"
	noteNotRegular = "(not a regular file: a link, folder or submodule)"
	noteUnreadable = "(could not read this file)"
	noteNoLines    = "(no lines changed)"
)

// ChangedSince lists what the working tree at o.Root changed from the base
// commit: committed, staged, unstaged and untracked files alike, as a
// reviewer sees a branch. Like git-diff it runs git with fixed arguments and
// no external programs, and it leaves out the files the session's denylist
// refuses to read. A file whose content is larger than perFile bytes is not
// read. The changes listed take at most total bytes as JSON, paths included,
// which is what a reply carries (JSON escapes a < or an & to six bytes, so
// the size of the text is no measure): the files after that are counted in
// omitted, and no git is run for them, so a branch of thousands of files
// neither takes long nor outgrows a reply. A file git cannot read gets a note
// of its own; only a failed listing or a cancelled ctx fails the whole call.
func ChangedSince(ctx context.Context, o Options, base string, perFile, total int) (changes []Change, omitted int, err error) {
	if base == "" || strings.HasPrefix(base, "-") {
		return nil, 0, errors.New("a base commit is required")
	}
	// Names only, so a long list is not cut where the output limit would
	// leave half a path.
	listing := o
	listing.MaxOutput = 16 << 20
	tracked, err := runGit(ctx, listing, "diff", "--name-status", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", base, "--")
	if err != nil {
		return nil, 0, err
	}
	untracked, err := runGit(ctx, listing, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, 0, err
	}
	var named []Change
	fields := strings.Split(tracked, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		named = append(named, Change{Path: fields[i+1], Status: fields[i][:1]})
	}
	for _, name := range strings.Split(untracked, "\x00") {
		if name != "" {
			named = append(named, Change{Path: name, Status: "A"})
		}
	}
	return renderChanges(ctx, o, named, blobAt(ctx, o, base), perFile, total)
}

var objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// A taskSpan is a run of edits to one path. The mode and object ID
// on each side tell us whether the next range picks up where this one
// ended. An empty head denotes the working tree.
type taskSpan struct {
	base, head string
	old, now   string
}

func (v taskSpan) status() string {
	if strings.HasPrefix(v.old, "000000") {
		return "A"
	}
	if strings.HasPrefix(v.now, "000000") {
		return "D"
	}
	return "M"
}

// Git leaves an unstaged object's ID at zero. Ask for an actual
// comparison against the start of this span, including the mode.
// A recreated deletion is untracked and invisible to git diff, so
// compare regular files within the workspace read limit ourselves.
func (v taskSpan) restored(ctx context.Context, o Options, path string) bool {
	if !strings.HasPrefix(v.old, "100") {
		return false
	}
	if v.now != "untracked" {
		if v.old[:6] != v.now[:6] || strings.Trim(v.now[6:], "0") != "" {
			return false
		}
		_, err := runGit(ctx, o, "--literal-pathspecs", "diff", "--quiet", "--no-renames", "--no-ext-diff", "--no-textconv", v.base, "--", path)
		return err == nil
	}
	pin, err := os.OpenRoot(o.Root)
	if err != nil {
		return false
	}
	defer pin.Close()
	info, err := pin.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || (info.Mode()&0100 != 0) != (v.old[:6] == "100755") {
		return false
	}
	current, note := workingFile(pin)(path, int(o.MaxReadBytes))
	if note != "" || current == nil {
		return false
	}
	original, note := blobAt(ctx, o, v.base)(path, len(current))
	return note == "" && bytes.Equal(original, current)
}

// TaskChanges folds contiguous edits, keeping separate diffs where an
// upstream contributor edited the same path between task landings.
func TaskChanges(ctx context.Context, o Options, start string, landings []log.Landing, perFile, total int) ([]Change, int, error) {
	if !objectID.MatchString(start) {
		return nil, 0, errors.New("invalid worktree base")
	}
	paths := map[string][]taskSpan{}
	deny := denylist(o)
	appendSpan := func(path string, v taskSpan) {
		if deny.Denies(path) != "" {
			return
		}
		spans := paths[path]
		if n := len(spans); n > 0 && spans[n-1].now == v.old {
			v.base, v.old = spans[n-1].base, spans[n-1].old
			spans = spans[:n-1]
			if v.head == "" && v.restored(ctx, o, path) {
				paths[path] = spans
				return
			}
		}
		if v.old != v.now {
			spans = append(spans, v)
		}
		paths[path] = spans
	}
	const limit = 16 << 20
	add := func(base, head string) error {
		args := []string{"diff", "--raw", "--no-abbrev", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", base}
		if head != "" {
			args = append(args, head)
		}
		raw, err := runGitLimit(ctx, o, limit, append(args, "--")...)
		if err != nil {
			return err
		}
		fields := strings.Split(raw, "\x00")
		for i := 0; i+1 < len(fields); i += 2 {
			f := strings.Fields(fields[i])
			if len(f) != 5 || fields[i+1] == "" {
				return errors.New("incomplete worktree comparison")
			}
			appendSpan(fields[i+1], taskSpan{base: base, head: head,
				old: strings.TrimPrefix(f[0], ":") + f[2], now: f[1] + f[3]})
		}
		return nil
	}
	for i, r := range landings {
		if !objectID.MatchString(r.Base) || !objectID.MatchString(r.Head) {
			return nil, 0, errors.New("invalid landing range")
		}
		// A rejected push may have reached the primary before a mirror
		// failed. Keep it when the new base contains it, even after an
		// unrelated advance. Otherwise the retry replaces the old range.
		if i+1 < len(landings) && (r.State == "push failed" || r.State == "not published") {
			next := landings[i+1].Base
			if !objectID.MatchString(next) {
				return nil, 0, errors.New("invalid landing range")
			}
			if _, err := runGit(ctx, o, "merge-base", "--is-ancestor", r.Head, next); err != nil && ctx.Err() == nil {
				continue
			}
		}
		if err := add(r.Base, r.Head); err != nil {
			return nil, 0, err
		}
	}
	// A conflict leaves HEAD detached on the new base. Never compare it
	// with the original branch point while the rebase is unfinished.
	l := lander{ctx: ctx, o: o, env: landEnv(o)}
	if inRebase(l, o.Root) {
		onto, _, err := l.rebaseRange()
		if err != nil {
			return nil, 0, err
		}
		start = onto
	}
	if err := add(start, "HEAD"); err != nil {
		return nil, 0, err
	}
	if err := add("HEAD", ""); err != nil {
		return nil, 0, err
	}
	others, err := runGitLimit(ctx, o, limit, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, 0, err
	}
	for _, path := range strings.Split(others, "\x00") {
		if path == "" {
			continue
		}
		appendSpan(path, taskSpan{base: "HEAD", old: strings.Repeat("0", 6+len(start)), now: "untracked"})
	}
	var named []Change
	for path, spans := range paths {
		if len(spans) == 0 {
			continue
		}
		last := spans[len(spans)-1]
		status := last.status()
		if len(spans) > 1 {
			// The path has multiple independent patches rather than a
			// single addition or deletion.
			status = "M"
		}
		named = append(named, Change{Path: path, Status: status, Uncommitted: last.head == ""})
	}
	slices.SortFunc(named, func(a, b Change) int { return strings.Compare(a.Path, b.Path) })
	return renderNamed(ctx, o, named, perFile, total, func(pin *os.Root, c Change) string {
		var out strings.Builder
		spans := paths[c.Path]
		contextLines := 3
		if len(spans) > 1 {
			contextLines = 0
		}
		for _, v := range spans {
			c.Status = v.status()
			now := workingFile(pin)
			if v.head != "" {
				if c.Status != "D" && !strings.HasPrefix(v.now, "100") {
					return noteNotRegular
				}
				now = blobAt(ctx, o, v.head)
			}
			diff := changeDiff(blobAt(ctx, o, v.base), now, c, perFile, contextLines)
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			if len(spans) > 1 && out.Len()+len(diff) > perFile {
				return noteTooLarge
			}
			out.WriteString(diff)
		}
		return out.String()
	})
}

// blobAt reads files as a commit or tree has them.
func blobAt(ctx context.Context, o Options, base string) func(string, int) ([]byte, string) {
	return func(path string, limit int) ([]byte, string) {
		// A submodule the base had has no object to read here.
		size, err := runGit(ctx, o, "cat-file", "-s", base+":"+path)
		if err != nil {
			return nil, noteUnreadable
		}
		if n, err := strconv.Atoi(strings.TrimSpace(size)); err != nil || n > limit {
			return nil, noteTooLarge
		}
		out, err := runGitLimit(ctx, o, limit, "cat-file", "blob", base+":"+path)
		if err != nil {
			return nil, noteUnreadable
		}
		return []byte(out), ""
	}
}

// ChangedSinceCheckpoint is ChangedSince from a turn's checkpoint: the files
// that differ between it and the workspace now, untracked ones among them,
// which the person's own index does not know.
func ChangedSinceCheckpoint(ctx context.Context, o Options, commit string, perFile, total int) (changes []Change, omitted int, err error) {
	index, done, err := tempIndex()
	if err != nil {
		return nil, 0, err
	}
	defer done()
	now, err := snapshotTree(ctx, o, index)
	if err != nil {
		return nil, 0, err
	}
	out, err := checkpointGit(ctx, o, index, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-status", commit+"^{tree}", now)
	if err != nil {
		return nil, 0, err
	}
	var named []Change
	fields := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		named = append(named, Change{Path: fields[i+1], Status: fields[i][:1]})
	}
	return renderChanges(ctx, o, named, blobAt(ctx, o, commit), perFile, total)
}

// ChangedSinceTurn is the same in a folder that is no git work tree, from a
// turn its store keeps.
func ChangedSinceTurn(ctx context.Context, o Options, store turnkeep.Store, task, turn string, perFile, total int) (changes []Change, omitted int, err error) {
	found, err := store.Changes(ctx, TurnFolder(o), task, turn)
	if err != nil {
		return nil, 0, err
	}
	var named []Change
	for _, c := range found {
		named = append(named, Change{Path: c.Path, Status: c.Status})
	}
	return renderChanges(ctx, o, named, func(path string, limit int) ([]byte, string) {
		if raw, ok := store.Content(task, turn, path, int64(limit)); ok {
			return raw, ""
		}
		return nil, noteTooLarge
	}, perFile, total)
}

// TurnFolder is the root as a store of turns keeps it: without what the
// denylist refuses to read.
func TurnFolder(o Options) turnkeep.Folder {
	deny := denylist(o)
	return turnkeep.Folder{Root: o.Root, Deny: func(rel string) bool { return deny.Denies(rel) != "" }}
}

// renderChanges gives each named change its diff, before reading the file as
// it was, up to the limits ChangedSince states. With perFile 0 it reads no
// file and gives no diff: the names alone.
func renderChanges(ctx context.Context, o Options, named []Change, before func(string, int) ([]byte, string), perFile, total int) (changes []Change, omitted int, err error) {
	return renderNamed(ctx, o, named, perFile, total, func(pin *os.Root, c Change) string {
		return changeDiff(before, workingFile(pin), c, perFile, 3)
	})
}

func renderNamed(ctx context.Context, o Options, named []Change, perFile, total int, render func(*os.Root, Change) string) (changes []Change, omitted int, err error) {
	pin, err := os.OpenRoot(o.Root)
	if err != nil {
		return nil, 0, err
	}
	defer pin.Close()
	deny := denylist(o)
	used, full := 0, false
	for _, c := range named {
		if deny.Denies(c.Path) != "" {
			continue
		}
		if full {
			omitted++
			continue
		}
		if perFile > 0 {
			c.Diff = render(pin, c)
		}
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		// A Change always marshals; the comma is the one between entries.
		encoded, _ := json.Marshal(c)
		if used+len(encoded)+1 > total {
			full = true
			omitted++
			continue
		}
		used += len(encoded) + 1
		changes = append(changes, c)
	}
	return changes, omitted, nil
}

// workingFile never follows a link out of the root.
func workingFile(pin *os.Root) func(string, int) ([]byte, string) {
	return func(path string, limit int) ([]byte, string) {
		info, err := pin.Lstat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			return nil, ""
		case err != nil:
			return nil, noteUnreadable
		case !info.Mode().IsRegular():
			return nil, noteNotRegular
		case info.Size() > int64(limit):
			return nil, noteTooLarge
		}
		raw, err := pin.ReadFile(path)
		if err != nil {
			return nil, noteUnreadable
		}
		return raw, ""
	}
}

// changeDiff renders one change as a unified diff, or as a note when there
// are no lines to show.
func changeDiff(was, now func(string, int) ([]byte, string), c Change, limit, contextLines int) string {
	var before, after []byte
	var note string
	if c.Status != "D" {
		if after, note = now(c.Path, limit); note != "" {
			return note
		}
	}
	if c.Status != "A" {
		if before, note = was(c.Path, limit); note != "" {
			return note
		}
	}
	if bytes.IndexByte(before, 0) >= 0 || bytes.IndexByte(after, 0) >= 0 {
		return noteBinary
	}
	diff := Unified(c.Path, string(before), string(after), contextLines)
	// A change of mode alone, or an empty file, has headers and no lines.
	if !strings.Contains(diff, "\n@@ ") {
		if strings.Contains(diff, noteTooLarge) {
			return noteTooLarge
		}
		return noteNoLines
	}
	return diff
}

// runGit runs one fixed git command in the root and returns its output, or
// an error carrying git's own message.
func runGit(parent context.Context, o Options, args ...string) (string, error) {
	return runGitLimit(parent, o, o.MaxOutput, args...)
}

// gitCommand is git run in dir with env: no pager, no colour, no filesystem
// monitor, the settings in config (key=value) on top, and a process group of
// its own that cancelling ctx kills whole. Both runners of git, runGitLimit
// and the lander's, start from it.
func gitCommand(ctx context.Context, dir string, env, config, args []string) *exec.Cmd {
	full := []string{"--no-pager", "--no-optional-locks", "-c", "core.fsmonitor=false", "-c", "color.ui=false"}
	for _, kv := range config {
		full = append(full, "-c", kv)
	}
	cmd := exec.CommandContext(ctx, "git", append(full, args...)...)
	cmd.Dir = dir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	return cmd
}

// runGitLimit is runGit with its own cap on what it returns: a file's whole
// content (cat-file) must not be cut at the size of a tool's answer.
func runGitLimit(parent context.Context, o Options, limit int, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, gitTimeout)
	defer cancel()
	cmd := gitCommand(ctx, o.Root, append(scrubEnv(o.EnvAllow), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0"), []string{"core.pager=cat"}, args)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &capped{buf: &stdout, n: limit}
	cmd.Stderr = &capped{buf: &stderr, n: 4096}
	err := cmd.Run()
	if parent.Err() != nil {
		return "", parent.Err()
	}
	if ctx.Err() != nil {
		return "", fmt.Errorf("git %s timed out after %s", args[0], gitTimeout)
	}
	if errors.Is(err, exec.ErrNotFound) {
		return "", fmt.Errorf("git %s: git is not installed", args[0])
	}
	if err != nil {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// isGitWorkTree reports whether root holds a .git directory or file (a
// worktree or submodule), where git is the undo and the git tools apply.
func isGitWorkTree(root string) bool {
	_, err := os.Stat(filepath.Join(root, ".git"))
	return err == nil
}
