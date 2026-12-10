package core

// Turn checkpoints (ADR 65): in a session with a work box, the workspace is
// kept in git before each turn (prim.TakeCheckpoint), and "undo this turn"
// puts it back. A command in the box may delete what it likes in the
// workspace, which is why nothing asks about rm -rf: the turn's checkpoint
// has it.

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/prim"
)

// checkpointOptions are the options git runs with for a checkpoint: the
// repository, and the environment a primitive's git has.
func (s *Session) checkpointOptions() prim.Options { return prim.DefaultOptions(s.opts.Repo) }

// checkpointTurn keeps the workspace before the turn that began at the
// user.msg numbered turn, in a session with a work box and a git work
// tree. A checkpoint that cannot be made is a note: the turn goes on.
func (s *Session) checkpointTurn(ctx context.Context, turn uint64) {
	if s.box == nil {
		return
	}
	// Once a session, the repository's checkpoints older than two weeks go.
	s.pruneOnce.Do(func() {
		if n, err := prim.PruneCheckpoints(ctx, s.checkpointOptions(), time.Now()); err == nil && n > 0 {
			s.note(fmt.Sprintf("Removed %d turn checkpoints older than two weeks from this repository.", n))
		}
	})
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

// UndoTurn puts the workspace back as it was before the turn that began at
// the user.msg numbered turn, on a person's behalf: what the turn and those
// after it changed is written back, and what they added is removed. What
// the workspace held just before is kept as a checkpoint too, so the undo
// can itself be undone with git. Files git ignores, and what lies outside
// the workspace, are not touched. It runs as the session's work, so not
// during a turn, and its outcome arrives as a policy.result event named
// "undo" carrying the returned ID.
func (s *Session) UndoTurn(turn uint64, actor string) (string, error) {
	if actor == "" {
		return "", fmt.Errorf("undo: actor is required")
	}
	o := s.checkpointOptions()
	commit, err := prim.Checkpoint(context.Background(), o, prim.CheckpointRef(s.id, int64(turn)))
	if err != nil {
		return "", fmt.Errorf("undo: turn %d of this task has no checkpoint", turn)
	}
	id := "i" + rand.Text()
	err = s.startTurn(func(ctx context.Context) error {
		result := event.Policy{ID: id, Name: "undo"}
		keep := prim.CheckpointRef(s.id, int64(turn)) + "-undone-" + time.Now().UTC().Format("20060102T150405Z")
		changed, err := prim.RestoreCheckpoint(ctx, o, commit, keep, fmt.Sprintf("nodwyn: the workspace before undoing turn %d of task %s", turn, s.id))
		if err != nil {
			result.Err = err.Error()
		} else {
			result.Saved = true
			text := fmt.Sprintf("The workspace was put back as it was before turn %d, by %s: %d files changed", turn, actor, len(changed))
			if len(changed) > 0 {
				shown := changed[:min(len(changed), 20)]
				text += " (" + strings.Join(shown, ", ")
				if len(changed) > len(shown) {
					text += fmt.Sprintf(" and %d more", len(changed)-len(shown))
				}
				text += ")"
			}
			text += ". What it held before the undo is kept at " + keep + "."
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
