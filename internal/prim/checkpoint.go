package prim

// Turn checkpoints (ADR 65): before a turn in the work box, the workspace
// is kept in git's object store, its tracked files and the untracked ones
// git does not ignore, as a commit under a nodwyn ref. "Undo this turn"
// puts that state back. This replaces asking about rm -rf: a command in the
// box may delete what it likes in the workspace, and the turn's checkpoint
// has it.
//
// The person's index, stash and branches are not touched: the snapshot is
// made in a temporary index (GIT_INDEX_FILE), and the commit is reachable
// only from its ref. What git ignores (build output, node_modules, .env) is
// not kept, and neither is what lies outside the workspace.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// checkpointTimeout bounds making or restoring one checkpoint: git reads
// the whole work tree, as git status does.
const checkpointTimeout = 2 * time.Minute

// ErrNotGitWorkTree is TakeCheckpoint's answer outside a git work tree,
// where there is no checkpoint to keep.
var ErrNotGitWorkTree = errors.New("not a git work tree")

// CheckpointRef is the ref a session's checkpoint before the turn that
// began at a log sequence number is kept under.
func CheckpointRef(session string, turn int64) string {
	return "refs/nodwyn/turns/" + session + "/" + strconv.FormatInt(turn, 10)
}

// checkpointGit runs git in root with a temporary index of its own.
func checkpointGit(ctx context.Context, o Options, index string, stdin []byte, args ...string) (string, error) {
	env := append(scrubEnv(o.EnvAllow), "GIT_TERMINAL_PROMPT=0", "GIT_INDEX_FILE="+index,
		"GIT_AUTHOR_NAME=nodwyn", "GIT_AUTHOR_EMAIL=nodwyn@localhost", "GIT_COMMITTER_NAME=nodwyn", "GIT_COMMITTER_EMAIL=nodwyn@localhost")
	cmd := gitCommand(ctx, o.Root, env, []string{"core.hooksPath=/dev/null"}, args)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// snapshotTree writes the work tree as git sees it (tracked files and the
// untracked ones it does not ignore) as a tree, through a temporary index
// seeded from HEAD so that only what changed is hashed.
func snapshotTree(ctx context.Context, o Options, index string) (string, error) {
	if _, err := checkpointGit(ctx, o, index, nil, "rev-parse", "--verify", "-q", "HEAD"); err == nil {
		if _, err := checkpointGit(ctx, o, index, nil, "read-tree", "HEAD"); err != nil {
			return "", err
		}
	}
	if _, err := checkpointGit(ctx, o, index, nil, "add", "-A", "--", "."); err != nil {
		return "", err
	}
	return checkpointGit(ctx, o, index, nil, "write-tree")
}

// tempIndex is a path for a temporary index, in a directory of its own
// that the returned function removes.
func tempIndex() (string, func(), error) {
	dir, err := os.MkdirTemp("", "nodwyn-index-")
	if err != nil {
		return "", nil, err
	}
	return filepath.Join(dir, "index"), func() { os.RemoveAll(dir) }, nil
}

// TakeCheckpoint keeps the workspace as it is now under ref, and returns
// the commit.
func TakeCheckpoint(parent context.Context, o Options, ref, message string) (string, error) {
	if !isGitWorkTree(o.Root) {
		return "", ErrNotGitWorkTree
	}
	ctx, cancel := context.WithTimeout(parent, checkpointTimeout)
	defer cancel()
	index, done, err := tempIndex()
	if err != nil {
		return "", err
	}
	defer done()
	tree, err := snapshotTree(ctx, o, index)
	if err != nil {
		return "", err
	}
	args := []string{"commit-tree", tree, "-m", message}
	if head, err := checkpointGit(ctx, o, index, nil, "rev-parse", "--verify", "-q", "HEAD"); err == nil {
		args = append(args, "-p", head)
	}
	commit, err := checkpointGit(ctx, o, index, nil, args...)
	if err != nil {
		return "", err
	}
	if _, err := checkpointGit(ctx, o, index, nil, "update-ref", ref, commit); err != nil {
		return "", err
	}
	return commit, nil
}

// Checkpoint resolves a checkpoint's ref to its commit.
func Checkpoint(parent context.Context, o Options, ref string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, checkpointTimeout)
	defer cancel()
	index, done, err := tempIndex()
	if err != nil {
		return "", err
	}
	defer done()
	return checkpointGit(ctx, o, index, nil, "rev-parse", "--verify", "-q", ref+"^{commit}")
}

// RestoreCheckpoint puts the workspace back as commit has it: what changed
// since is written back, and what was added since is removed. What the
// workspace held just before is kept first under keep, so the undo can
// itself be undone. It returns the paths it changed.
func RestoreCheckpoint(parent context.Context, o Options, commit, keep, message string) ([]string, error) {
	ctx, cancel := context.WithTimeout(parent, checkpointTimeout)
	defer cancel()
	if _, err := TakeCheckpoint(ctx, o, keep, message); err != nil {
		return nil, fmt.Errorf("keeping the workspace before the undo: %w", err)
	}
	index, done, err := tempIndex()
	if err != nil {
		return nil, err
	}
	defer done()
	now, err := snapshotTree(ctx, o, index)
	if err != nil {
		return nil, err
	}
	diff, err := checkpointGit(ctx, o, index, nil, "diff-tree", "-r", "-z", "--no-renames", "--name-status", now, commit+"^{tree}")
	if err != nil {
		return nil, err
	}
	var write, remove []string
	fields := strings.Split(strings.TrimRight(diff, "\x00"), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		status, path := fields[i], fields[i+1]
		if status == "D" {
			remove = append(remove, path) // added since the checkpoint
		} else {
			write = append(write, path)
		}
	}
	if len(write) > 0 {
		if _, err := checkpointGit(ctx, o, index, nil, "read-tree", commit+"^{tree}"); err != nil {
			return nil, err
		}
		if _, err := checkpointGit(ctx, o, index, []byte(strings.Join(write, "\x00")+"\x00"), "checkout-index", "-f", "-z", "--stdin"); err != nil {
			return nil, err
		}
	}
	for _, p := range remove {
		abs := filepath.Join(o.Root, filepath.FromSlash(p))
		if err := os.Remove(abs); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		// Folders the turn made, now empty, go too; the workspace's own stay.
		for dir := filepath.Dir(abs); dir != o.Root && strings.HasPrefix(dir, o.Root+string(filepath.Separator)); dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
	return append(write, remove...), nil
}

// checkpointKeep is how long a turn's checkpoint is kept: long enough to
// undo a turn from last week, short enough that the objects a checkpoint
// holds alone (an untracked file since deleted) do not pile up in .git.
const checkpointKeep = 14 * 24 * time.Hour

// PruneCheckpoints removes the checkpoints of every session of the
// repository older than checkpointKeep, by their commit's date; git's own
// garbage collection then frees what only they held. It returns how many
// it removed.
func PruneCheckpoints(parent context.Context, o Options, now time.Time) (int, error) {
	if !isGitWorkTree(o.Root) {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(parent, checkpointTimeout)
	defer cancel()
	index, done, err := tempIndex()
	if err != nil {
		return 0, err
	}
	defer done()
	list, err := checkpointGit(ctx, o, index, nil, "for-each-ref", "--format=%(committerdate:unix) %(refname)", "refs/nodwyn/turns/")
	if err != nil {
		return 0, err
	}
	var deletes []string
	for _, line := range strings.Split(list, "\n") {
		when, ref, ok := strings.Cut(line, " ")
		secs, err := strconv.ParseInt(when, 10, 64)
		if !ok || err != nil || !strings.HasPrefix(ref, "refs/nodwyn/turns/") {
			continue
		}
		if now.Sub(time.Unix(secs, 0)) > checkpointKeep {
			deletes = append(deletes, "delete "+ref)
		}
	}
	if len(deletes) == 0 {
		return 0, nil
	}
	if _, err := checkpointGit(ctx, o, index, []byte(strings.Join(deletes, "\n")+"\n"), "update-ref", "--stdin"); err != nil {
		return 0, err
	}
	return len(deletes), nil
}
