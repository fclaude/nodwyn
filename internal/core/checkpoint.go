package core

// Turn checkpoints (ADR 65): in a session with a work box, the workspace is
// kept before each turn, and "undo this turn" puts it back. A command in the
// box may delete what it likes in the workspace, which is why nothing asks
// about rm -rf: the turn's checkpoint has it. In a git work tree git keeps it
// (prim.TakeCheckpoint); in any other folder nodwyn does, in its own data
// directory (internal/turnkeep, amended 2026-12-21).

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/prim"
	"github.com/fclaude/nodwyn/internal/turnkeep"
)

// checkpointOptions are the options git runs with for a checkpoint: the
// repository, and the environment a primitive's git has.
func (s *Session) checkpointOptions() prim.Options {
	o := prim.DefaultOptions(s.opts.Repo)
	o.Private = privateDirs(s.opts.Paths)
	return o
}

// turnStore is where a folder with no git of its own keeps its turns; ok is
// false in a git work tree, and for a session that keeps nothing on disk.
func (s *Session) turnStore() (store turnkeep.Store, ok bool) {
	dir := projectDir(s.opts.Paths.DataDir, s.opts.Repo)
	if dir == "" || prim.IsGitWorkTree(s.opts.Repo) {
		return turnkeep.Store{}, false
	}
	return turnkeep.Store{Dir: filepath.Join(dir, "turns")}, true
}

// projectsDir holds every folder's store.
func projectsDir(dataDir string) string { return filepath.Join(dataDir, "projects") }

// PruneTurns forgets the turns kept past their time in every folder without
// git, wherever a session is or was: they are copies of a person's files. The
// daemon runs it as it starts, and a session once.
func PruneTurns(dataDir string, now time.Time) error {
	if dataDir == "" {
		return nil
	}
	return turnkeep.Prune(projectsDir(dataDir), now)
}

// checkpointTurn keeps the workspace before the turn that began at the
// user.msg numbered turn, in a session with a work box. A checkpoint that
// cannot be made is a note: the turn goes on.
func (s *Session) checkpointTurn(ctx context.Context, turn uint64) {
	s.turnKept = ""
	if s.box == nil {
		return
	}
	// Once a session, the checkpoints older than two weeks go.
	s.pruneOnce.Do(func() {
		if n, err := prim.PruneCheckpoints(ctx, s.checkpointOptions(), time.Now()); err == nil && n > 0 {
			s.note(fmt.Sprintf("Removed %d turn checkpoints older than two weeks from this repository.", n))
		}
		if err := PruneTurns(s.opts.Paths.DataDir, time.Now()); err != nil {
			s.note("Old copies of folders could not be removed: " + err.Error())
		}
	})
	if store, ok := s.turnStore(); ok {
		err := store.Take(ctx, prim.TurnFolder(s.checkpointOptions()), s.id, strconv.FormatUint(turn, 10))
		switch {
		case errors.Is(err, turnkeep.ErrTooLarge):
			s.tooLargeOnce.Do(func() {
				s.note("Turns here cannot be undone: " + err.Error() + ".")
			})
		case err != nil:
			s.note("The folder before this turn could not be kept, so it cannot be undone: " + err.Error())
		default:
			s.turnKept = strconv.FormatUint(turn, 10)
			_, _ = s.Record(log.KindTurnSnapshot, log.TurnSnapshot{Turn: turn, Commit: log.FolderSnapshot})
		}
		return
	}
	commit, err := prim.TakeCheckpoint(ctx, s.checkpointOptions(), prim.CheckpointRef(s.id, int64(turn)),
		fmt.Sprintf("nodwyn: the workspace before turn %d of task %s", turn, s.id))
	if errors.Is(err, prim.ErrNotGitWorkTree) {
		return
	}
	if err != nil {
		s.note("The workspace before this turn could not be kept, so it cannot be undone: " + err.Error())
		return
	}
	_, _ = s.Record(log.KindTurnSnapshot, log.TurnSnapshot{Turn: turn, Commit: commit})
}

// folderChanged reports whether a folder without git differs from how the
// running turn found it; false when that was not kept.
func (s *Session) folderChanged(ctx context.Context) bool {
	store, ok := s.turnStore()
	if !ok || s.turnKept == "" {
		return false
	}
	changes, err := store.Changes(ctx, prim.TurnFolder(s.checkpointOptions()), s.id, s.turnKept)
	return err == nil && len(changes) > 0
}

// WorkspaceState names what the session's folder, and each folder mounted
// beside it that it may write, hold now. A run compares it across a turn to
// see whether the turn changed anything (ADR 18, amended 2026-12-21); it needs
// no work box and keeps nothing.
func (s *Session) WorkspaceState(ctx context.Context) (string, error) {
	store, _ := s.turnStore()
	o := s.checkpointOptions()
	state, err := prim.WorkspaceState(ctx, o, store)
	if err != nil {
		return "", err
	}
	for _, m := range s.workspace.Mounts {
		if m.Access != "write" {
			continue
		}
		o.Root = m.Path
		mounted, err := prim.WorkspaceState(ctx, o, turnkeep.Store{})
		if err != nil {
			return "", fmt.Errorf("%s: %w", m.Path, err)
		}
		state += " " + mounted
	}
	return state, nil
}

// keptTurns are the names the session's checkpoints have, in either store.
func (s *Session) keptTurns(ctx context.Context) []string {
	if store, ok := s.turnStore(); ok {
		return store.Turns(s.id)
	}
	if !prim.IsGitWorkTree(s.opts.Repo) {
		return nil
	}
	names, _ := prim.Checkpoints(ctx, s.checkpointOptions(), s.id)
	return names
}

// undoneMark joins a turn's number to the time of an undo of it, in the name
// of the state that undo replaced.
const undoneMark = "-undone-"

// UndoTurn puts the workspace back as it was before the turn that began at
// the user.msg numbered turn, on a person's behalf: what the turn and those
// after it changed is written back, and what they added is removed. What the
// workspace held just before is kept too, and with redo that is what is put
// back: the latest undo of the turn is itself undone. What was not kept (what
// git ignores, a credential file) and what lies outside the workspace are not
// touched. It runs as the session's work, so not during a turn, and its
// outcome arrives as a policy.result event named "undo" carrying the returned
// ID.
func (s *Session) UndoTurn(turn uint64, redo bool, actor string) (string, error) {
	if actor == "" {
		return "", fmt.Errorf("undo: actor is required")
	}
	o, name := s.checkpointOptions(), strconv.FormatUint(turn, 10)
	names := s.keptTurns(context.Background())
	keep := name + undoneMark + time.Now().UTC().Format("20060102T150405.000Z")
	was := fmt.Sprintf("as it was before turn %d", turn)
	if redo {
		undone := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !strings.HasPrefix(n, name+undoneMark) })
		if len(undone) == 0 {
			return "", fmt.Errorf("undo: turn %d of this task was not undone", turn)
		}
		name = slices.Max(undone)
		was = fmt.Sprintf("as it was before the undo of turn %d", turn)
	} else if !slices.Contains(names, name) {
		return "", fmt.Errorf("undo: turn %d of this task has no checkpoint", turn)
	}
	restore := func(ctx context.Context) (changed, left []string, err error) {
		if store, ok := s.turnStore(); ok {
			return store.Restore(ctx, prim.TurnFolder(o), s.id, name, keep)
		}
		commit, err := prim.Checkpoint(ctx, o, prim.CheckpointRefs(s.id)+name)
		if err != nil {
			return nil, nil, err
		}
		return prim.RestoreCheckpoint(ctx, o, commit, prim.CheckpointRefs(s.id)+keep, fmt.Sprintf("nodwyn: the workspace before undoing turn %d of task %s", turn, s.id))
	}
	id := "i" + rand.Text()
	err := s.startTurn(func(ctx context.Context) error {
		result := event.Policy{ID: id, Name: "undo"}
		changed, left, err := restore(ctx)
		if err != nil {
			result.Err = err.Error()
		} else {
			result.Saved = true
		}
		if err == nil || len(changed) > 0 {
			text := fmt.Sprintf("The workspace was put back %s, by %s: %d files changed%s.", was, actor, len(changed), listed(changed))
			if err != nil {
				text += " Not all of it: " + err.Error() + "."
			}
			if len(left) > 0 {
				text += fmt.Sprintf(" Left alone, since they were not kept: %d%s.", len(left), listed(left))
			}
			text += " What it held just before is kept for two weeks."
			if _, rerr := s.Record(log.KindNote, log.Note{Text: text}); rerr != nil {
				err = rerr
			}
		}
		s.Emit(event.Event{Kind: event.PolicyResult, Payload: result})
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// listed names the first of some paths, for a note.
func listed(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	shown := paths[:min(len(paths), 20)]
	text := " (" + strings.Join(shown, ", ")
	if len(paths) > len(shown) {
		text += fmt.Sprintf(" and %d more", len(paths)-len(shown))
	}
	return text + ")"
}

// The most changed files a turn.changes names, and how long finding them may
// hold a turn's end.
const (
	maxTurnChanges     = 200
	maxChangeNames     = 1 << 20 // bytes of names read before the rest are only counted
	turnChangesTimeout = 20 * time.Second
)

// recordChanges records which files the task has changed (turn.changes), at
// the end of work that began at the event numbered first: what a command
// changed is in no guard.decision, and a list made of those alone called a
// task that rewrote a tree "No files changed". It is recorded the first time,
// when it differs from the last, and after a file tool wrote, whose
// guard.decision a listing counts until then. A comparison that fails records
// nothing: the review says why when it is opened.
func (s *Session) recordChanges(first int) {
	var landing *log.Landing
	ctx, cancel := context.WithTimeout(context.Background(), turnChangesTimeout)
	defer cancel()
	var changes []prim.Change
	var omitted int
	var err error
	if s.worktree != nil {
		changes, omitted, landing, err = s.WorktreeChanges(ctx, 0, maxChangeNames)
	} else {
		changes, omitted, _, err = s.Changed(ctx, 0, maxChangeNames)
	}
	if err != nil {
		return
	}
	now := log.TurnChanges{Landing: landing, Files: []log.FileChange{}, Omitted: omitted}
	listed := map[string]bool{}
	for _, c := range changes {
		listed[c.Path] = true
		if len(now.Files) == maxTurnChanges {
			now.Omitted++
			continue
		}
		now.Files = append(now.Files, log.FileChange{Path: c.Path, Status: c.Status, Uncommitted: c.Uncommitted})
	}
	var inside []string
	wrote := false
	for _, ev := range s.EventsSoFar()[first:] {
		var d log.GuardDecision
		if ev.Kind != log.KindGuardDecision || ev.Decode(&d) != nil || !d.Wrote() {
			continue
		}
		wrote = true
		switch {
		case listed[d.Path]:
		case filepath.IsAbs(d.Path):
			listed[d.Path] = true
			now.Outside = append(now.Outside, d.Path)
		default:
			listed[d.Path] = true
			inside = append(inside, d.Path)
		}
	}
	if _, ok := s.turnStore(); !ok {
		ignored, _ := prim.Ignored(ctx, s.checkpointOptions(), inside)
		for _, path := range inside {
			if ignored[path] {
				now.Outside = append(now.Outside, path)
			}
		}
	}
	files := fmt.Sprint(now.Files, now.Omitted, now.Landing)
	if !wrote && s.changesSaid != nil && *s.changesSaid == files {
		return
	}
	if _, err := s.Record(log.KindTurnChanges, now); err == nil {
		s.changesSaid = &files
	}
}

// WorktreeChanges is shared by turn totals and the live review. Restoring
// a removed checkout resets the unlanded comparison, preserving the receipts
// and files of previous landings. Undo keeps its own original checkpoint.
func (s *Session) WorktreeChanges(ctx context.Context, perFile, total int) ([]prim.Change, int, *log.Landing, error) {
	if s.worktree == nil {
		return nil, 0, nil, errors.New("no worktree")
	}
	start := s.worktree.BaseCommit
	var history []log.Landing
	var latest *log.Landing
	for _, ev := range s.EventsSoFar() {
		switch ev.Kind {
		case log.KindWorktreeRestore:
			start = s.worktree.BaseCommit
		case log.KindWorktreeLand:
			var rec log.Landing
			if err := ev.Decode(&rec); err != nil {
				return nil, 0, nil, err
			}
			history = append(history, rec)
			latest = &rec
			start = rec.Head
		}
	}
	changes, omitted, err := prim.TaskChanges(ctx, s.checkpointOptions(), start, history, perFile, total)
	return changes, omitted, latest, err
}

// ErrNoTurnKept is Changed's answer for a task none of whose turns is kept.
var ErrNoTurnKept = errors.New("none of this task's turns is kept, so what it changed is not known")

// Changed lists what the workspace changed since the task's first turn that
// is still kept, and when that was: the person's own edits meanwhile are
// among them, as they are in a branch.
func (s *Session) Changed(ctx context.Context, perFile, total int) (changes []prim.Change, omitted int, since time.Time, err error) {
	var turns []uint64
	for _, n := range s.keptTurns(ctx) {
		if turn, err := strconv.ParseUint(n, 10, 64); err == nil {
			turns = append(turns, turn)
		}
	}
	if len(turns) == 0 {
		return nil, 0, time.Time{}, ErrNoTurnKept
	}
	first, o := slices.Min(turns), s.checkpointOptions()
	if store, ok := s.turnStore(); ok {
		name := strconv.FormatUint(first, 10)
		since, err = store.Taken(s.id, name)
		if err == nil {
			changes, omitted, err = prim.ChangedSinceTurn(ctx, o, store, s.id, name, perFile, total)
		}
		return changes, omitted, since, err
	}
	commit, err := prim.Checkpoint(ctx, o, prim.CheckpointRef(s.id, int64(first)))
	if err == nil {
		since, err = prim.CheckpointTime(ctx, o, commit)
	}
	if err == nil {
		changes, omitted, err = prim.ChangedSinceCheckpoint(ctx, o, commit, perFile, total)
	}
	return changes, omitted, since, err
}
