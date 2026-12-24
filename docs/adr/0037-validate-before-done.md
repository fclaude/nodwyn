# ADR 0037: Work on nodwyn is validated before it is called done

- Status: **accepted**, as it stands on 2026-12-23
- Date: 2026-10-03
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0037-validate-before-done.md`

## Rule

This is about work on this repository, not about what nodwyn does elsewhere.

- **`make validate`** (`scripts/validate`, the `validate` tool in a session here) runs
  before work is called done. Its last line says PASS or FAIL, and the answer quotes the
  summary, warnings included.
- **It measures the branch from where it left the main line**, counting committed,
  staged, unstaged and untracked files. An upstream is the base only if it is a main
  line itself.
- **It chooses checks by the files that changed**, and runs them at the same time:
  - `gofmt`, and `node --check` for the console's scripts;
  - `make accept`, for anything but documentation no test reads;
  - every browser check, for a change to anything but a Go test under `internal/`,
    `cmd/` or `test/fakes/`, to `test/browser/`, or to `go.mod` and `go.sum`. Without
    Node or Playwright this fails and is not skipped;
  - the release publisher's tests, when it changes.
- **It runs each changed Go test on the unchanged code**, in a clean copy and never
  through a stash. A test that passes there is a warning, since it does not test a fix.
  One that does not compile there says nothing.
- **It sorts a browser check that fails.** It runs it again, then on the unchanged code.
  Only one that fails with the change and passes without it fails the run. A flaky one,
  or one that failed before the change too, is a warning to answer.
- **It warns about what a diff can show**: a change to the prompts without ADR 32, to
  the wire schema without the protocol document, to code without a test, to the console
  without a browser check; a test or scenario removed; a file edited in the guard,
  bindings, keychain, egress, redaction or exfiltration suite; a test's setup whose
  errors are dropped.
- **Each command leads its own process group**, writes to a file and has a time limit.
  The group is stopped when the command ends or validate is interrupted.
- **It can run on the Gitea runner.** A branch named `check/...` pushed there is
  validated by the runner, so the machine a person works at does not have to. The
  summary in that job's log counts as a run here does.
- **A test that skips is not one that passed.** The suite prints every skip, and the
  Gitea check fails on one its workflow does not name.
- **`make check`** is the quick gate between edits: build, `gofmt`, `go vet` and the
  changed packages' tests, without the race detector. It replaces none of the above.
- **A session here is reminded**, by `.nodwyn/init.scm`:
  - a turn that changed files and ends without a passing validation of those contents is
    told so, at most twice. The reminder names what the model can run: the tool, or
    `make validate` through `shell-exec`;
  - once a session, a turn that changed Go or Scheme code is told if the change has no
    test, document or decision record. It adds them or says why none is needed.

  Only exit 0 with PASS, on contents that stayed the same throughout, counts. Contents
  means file bytes, executable bits and link targets, so committing or rebasing without
  a change to them keeps the result.
- **A browser check asserts what an action did**, fails on any error the page logs that
  it did not name first, and waits for conditions and never for a time.

## Why

- Two sessions called the worktree feature done after `make accept` passed. The console
  toggle that had been asked for did nothing. Each session's own check only searched
  files for strings, and a test of "a clean close keeps attachments" passed on the code
  that deleted them. The rules were already written in `AGENTS.md`, and nothing checked
  them.
- Process groups and output files are there because a failed browser check left a server
  holding a pipe, and the session reading it waited ten minutes.
- Browser checks run for almost any host change because most of them start the real
  daemon. A map from check to package would go stale, and the whole suite takes about 30
  seconds.
- Full runs on a workstation took its memory from everything else on it, and could take
  the session that started them down too.
- The runner's image had no browser, tmux, tesseract, pandoc or bubblewrap. Twelve
  tests and scenarios skipped there at every push, and nothing said so.
- A removed test must be explained: `make accept` simply ran a smaller suite and passed.
- Contents are compared, and not git's status, because a turn that only committed what
  had been validated was told to validate again at least ten times.
- The question about a missing test, document or record moved tests from 88% to 94% of
  changes and documents from 61% to 77%, over 64 benchmark runs (ADR 32).

## Tried and dropped

- **Building the books.** That took 58 to 74% of a run, for PDFs nobody kept. The
  release flow builds them (ADR 42), so a LaTeX error shows only at a release.
- **A generated catalogue of the source**, checked at every change. No book printed it.
- **A check of the books' primitive tables.** The table is generated, and a Go test
  fails while it is stale (ADR 68).
- **Measuring from the branch's upstream, whatever it was.** A pushed branch then had
  "nothing to run".
- **Git's status and diff as the fingerprint.** It missed a second edit to an untracked
  file.

## Known limits

- The reminders are advice. A model can finish without validating, and its answer then
  has no summary to quote.
- In the work box a session writes `scripts/validate` and the `Makefile` without a
  question (ADR 65), and no warning names that change. Only `AGENTS.md`'s rule and the
  person reading the diff guard it.
- `.nodwyn/init.scm` runs only at a revision the person reviewed (ADR 45), but it loads
  `dev/*.scm` first, which that review does not fingerprint and a session may write.
- Browser checks the change edits are not run on the unchanged code unless they fail,
  so one that only finds an element still passes.
- Contents over 256 MiB, or a submodule, cannot be compared, and then nothing counts as
  validated.

## When it changed

- 2026-10-05: a branch with no upstream is measured from where it left the main line,
  and failing browser checks are sorted.
- 2026-10-07: validate builds no book, and its tool's description says so.
- 2026-10-16: browser checks run for host code, the release tests run, a pushed branch
  is measured from the main line, and removed or weakened checks are warnings.
- 2026-10-18: the reminder names what the model can run, and validation through the
  shell counts.
- 2026-12-19: the source catalogue is gone, and `make check` exists.
- 2026-12-23: a `check/` branch is validated on the Gitea runner, and an unexpected
  skip fails there.
