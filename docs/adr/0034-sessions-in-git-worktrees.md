# ADR 0034: Sessions in git worktrees

- Status: **accepted**, built for tasks started from the console, as it stands on
  2026-12-22; what was decided and never built is listed below
- Date: 2026-10-01
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0034-sessions-in-git-worktrees.md`

## Rule

1. **A task can have a worktree of its own.** The host makes it, because a person
   asked, before anything of the session loads. No primitive makes one, so the model
   cannot move where it works.
   - It is `<repo>/.nodwyn/worktrees/<id>` on a new branch `nodwyn/<id>`, from the
     commit `HEAD` names. A task started from a worktree gets a sibling of it.
   - Nothing uncommitted or untracked is carried over. The conversation says how many
     files were left out.
   - A bare repository, one with no commit, and a folder below the top level are
     refused in a sentence. So is a repository where `.nodwyn` or
     `.nodwyn/worktrees` is a link, since git would check the tree out wherever the
     link points.
   - In the console, **In a worktree** is checked for folders the daemon knows to be
     git repositories, and the choice is kept for each folder.
2. **The checkout is the root, and the repository is the project.** Tools, commands
   and `.nodwyn/init.scm` are the worktree's. Notes, connected tools, earlier tasks,
   the index, kept versions, mounted folders and project trust are the repository's.
3. **Closing loses nothing.** Close removes the worktree and its branch only when
   there is no change, no untracked or ignored file, and no commit the base lacks.
   Otherwise both stay, and the task resumes there. A missing worktree is made again on
   resume. If its branch is gone too, the new one starts from where the base is then,
   and that commit becomes the task's base.
4. **`git-land` lands the work in one step.** The model gives a commit message and
   nothing else: no branch, remote or flag. The step:
   - commits every change but the files `fs-read` refuses, which are left out even
     when already staged, and are named;
   - rebases the session's own commits onto the newest base, which is the base
     branch's upstream, fetched first, when it has one. A conflict stops it with the
     files named, and the next call goes on;
   - refuses a change that adds text shaped like a credential;
   - pushes by fast-forward, never forced;
   - moves the local base branch only when that is safe: by compare and swap when no
     checkout has it, or by fast-forward in a clean one.

   It asks each time, unless "Don't ask" is on (ADR 17). In a folder labelled `local`
   it neither fetches nor pushes (ADR 71).
5. **The model is told** which branch it is on, that others may work beside it, to
   land with `git-land` and not through the shell, never to turn signing off, and never
   to use `git stash`, which every worktree of a repository shares.
6. **Review** combines the immutable base-to-tip ranges from each landing
   and the work since. Join edits to the same path only when the earlier
   result matches the later starting version, including its mode. Otherwise
   show separate patches so upstream edits stay out of the task. Comparing the final tip to the initial checkout counted
   863 files for a three-file change. Keep both tips and the rebase base in the
   log. Report the push and each configured destination separately using a
   read-only ref check and known ancestry. Never add a push for verification.
   After a partial push, a new authorised landing of the same tip can retry missing destinations by fast-forward.
   It uses the recorded commit even if the primary has advanced. Comments go to the
   task as one ordinary message, with the line's number and not its text. **Land on
   BASE** sends the message a person would type.

## Why

- Tasks sharing one checkout share its files, index and stash. One task's edit showed
  up in another's test run, and a stash took another session's work.
- The worktree is inside the repository so that a backup of the folder holds work in
  progress. It is not in nodwyn's data directory, which tools may not reach.
- Ignored files count as work, because `git worktree remove` deletes them without a
  word. The first attempt lost uploads that way. Kept versions live in the
  repository's store for the opposite reason: inside the worktree they kept almost
  every one alive after its merge.
- `git-land` exists because "commit and push to main" was 34 of the 145 messages in 75
  session logs, and each session did it its own way. Messages broke on shell quoting 22
  times, a rebase hung ten minutes on a passphrase prompt, models turned signing off or
  loaded the person's SSH key, and one pushed a branch where main was meant.
- Git runs with the person's own agents, their SSH command or `core.sshCommand`, and
  every prompt off. A signed commit is signed as theirs, and a prompt nobody can answer
  fails at once. It never commits unsigned.
- A `core.hooksPath` inside the worktree or the repository's checkout refuses the
  landing: the model could have written the hooks that git-land's git would run with
  the person's authority.
- The credential check refuses and does not ask, because nothing in the step can say
  which text belongs.
- A line's text is left out of a review comment because it is file content, and the
  message carries the person's authority.
- Restoring clears only the task's own registration. `git worktree prune` also dropped
  worktrees on a disk that was not mounted.
- Making or reading a worktree does not hold the daemon's lock: hooks and filters may
  take two minutes, and every other client waited.

## Tried and dropped

- **Three primitives** (`git-commit`, `git-rebase`, `git-push`): one step instead.
- **Copying untracked settings into the worktree**: mounted folders come from the
  person's own list now (ADR 22).
- **Landing called directly from the console**: the person would write the commit
  message, and the model has read the work.
- **A worktree choice in the full-screen terminal client**: that client is gone
  (ADR 67).

## Known limits

- Decided and not built: `--worktree` and `--worktree-base` for line mode and
  `nodwyn run`, `nodwyn worktree list` and `remove`, a list of push addresses that
  would let `git-land` run unasked, a `git.push` log record, and grouping a worktree
  made by hand with its repository.
- Pushing the task's own branch, opening a pull request, and approving or rejecting a
  branch are not built.
- The check that refuses some folders as a task's root is the daemon's, not core's.
- A new worktree has no build caches, `node_modules` or `.env`, and submodules are not
  initialised.
- Abandoned worktrees with changes pile up; nothing removes them.
- Once landed, a mistake is public. Review comes before landing only if the person
  opens it.

## When it changed

- 2026-10-05: `git-land` built as one step, and review of a task's changes.
- 2026-10-08: a worktree became the console's default for git repositories. The
  terminal client got it too, without the daemon's root check.
- 2026-10-15: a worktree made again takes the commit it starts from as its base.
- 2026-10-23: "Don't ask" answers `git-land`.
- 2026-12-19: **Land on BASE** in the review.
