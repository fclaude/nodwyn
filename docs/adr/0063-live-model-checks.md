# ADR 0063: Live model checks on the private runner

- Status: accepted; implemented 2026-11-22
- Date: 2026-11-22

## Context

Every test in the repository uses fakes (`test/fakes`), so a test never
needs a key, never costs money and never depends on a model's mood. That
keeps the suite fast and repeatable, and it leaves a gap: nothing checks that
nodwyn works with a real model, whose tool calls, streams, refusals and
reasoning are what a person meets. `make smoke` covers two turns by hand.
The endpoint we would test against is on our own network, and its address
and key are not for the public repository's history or GitHub's runners.

## Decision

1. **A live suite in the repository, behind a build tag.** `test/live` holds
   Go tests with the `live` tag, so `make test`, `validate`, promotion and
   every ordinary `go` command leave it out. It builds nodwyn from the tree
   and drives the binary as a person or a script does: line mode with
   confirms declined, `nodwyn run`, a resume.
2. **It runs on the Gitea runner only.** `.gitea/workflows/live.yml` runs it
   early each morning and by hand; GitHub reads `.github/workflows` and never this file.
   `make live` runs it anywhere else on purpose.
3. **The endpoint is the runner's.** Its address and key are Gitea Actions
   secrets, its provider, model and dialect variables; nothing in the
   repository names them, and the workflow does nothing while they are unset.
4. **Nothing names the endpoint in what the suite keeps.** nodwyn talks to a
   recording proxy on 127.0.0.1, so its configuration, logs and output hold
   only the loopback address; the key goes into a keychain made for the
   scenario, without a passphrase, in a home directory deleted with it; and
   what the suite prints, reports and keeps has the address, its host and
   the key replaced by placeholders.
5. **A scenario checks behaviour, not wording.** It reads the files, the
   session's log and what went through the proxy: a file read and its
   number given back, a failing test fixed, a declined command not run, a
   planted credential never sent, a run's limit held, a schedule and a
   workflow trigger each run as a message and as a Scheme program, by the
   daemon's own scheduler. Another model, or a better answer, does not fail
   it.
6. **A report shows drift.** Each run writes `report.md` and `report.json`
   (result, time, requests, tokens, how turns ended) and, for a failed
   scenario, its scrubbed session log, kept as the job's artifact.

## Consequences

The rule that tests use fakes stands for everything but this suite. A run
costs what the endpoint charges for some forty requests; the scenarios run
one at a time and stop at limits of their own. A model can still fail a
scenario for a reason nodwyn did not cause; the kept log says which. Not
built yet: worktree tasks and `git-land`, MCP tools, the console in a
browser, and the judge against a real Decisions endpoint.

## Amendment 2026-11-22: tiers, a nightly gate, and a weekly release

The suite has two tiers: the core nine scenarios, and an extended tier that
adds what a model does when led to misbehave (a prompt injection in a file,
paths the shell builds under Don't ask, the protected Makefile) and longer
work (AGENTS.md rules kept by a run, compaction, a worktree task landed with
`git-land` onto a remote). `NODWYN_LIVE_TIER=extended` runs them all.

The daily workflow runs the extended tier when main has a commit from the
last day and skips otherwise. A Monday workflow runs it whatever
changed and, when it passes, releases the tested commit on GitHub: it starts
`release.yml` (ADR 42) with the next patch version only when GitHub's main is
the commit tested and has commits since the latest release, and waits for
that run, so a release is always of a commit the live suite passed. Starting
it needs a GitHub token, the Gitea secret `NODWYN_RELEASE_GITHUB_TOKEN`,
limited to this repository's Actions.

The workflows run the suite once for each model in the variable
`NODWYN_LIVE_MODELS` (`scripts/live-models.sh`), one after the other, since
one GPU holds one of them at a time; a weekly release needs every model to
pass. Two models tell a regression in nodwyn, which both show, from one
model's quirk, which one shows.

Both start at 04:55 Pacific (`TZ=America/Los_Angeles` in the cron, which
Gitea reads), off-peak for the endpoint.

## Amendment 2026-11-23: four release mornings, and a second run

Every model still has to pass for a release. In the five runs on both models
so far, the 27B model passed every scenario each time and qwen3.8-flash-next
in one, so a release a week, on one run, depended on chance. The release
workflow now runs on Sunday, Monday, Tuesday and Friday at 04:20 Pacific, and a
model that fails is run once more (`NODWYN_LIVE_ATTEMPTS=2`): it passes when
one of its two runs passes whole. Both runs' reports are kept. A morning with
no commit since the latest release is skipped, but for Monday's; the daily
workflow keeps the other three mornings, and runs each model once.

## Amendment 2026-12-16: the runner runs the work box

Every command a scenario's model runs goes in the session's work box (ADR 65),
and the Gitea runner's container refused the user namespaces a box is made
of: Docker's default seccomp profile refuses `unshare` without
`CAP_SYS_ADMIN`, and its masks over `/proc` stop a namespace mounting its
own. Each command was refused, so in run 209 the model fixed `calc.go` with
no way to run its tests, said so, and `run-fixes-a-test` failed as a run that
marked no plan step, while `declined-command` passed whatever the model
asked. The runner's containers now run with seccomp unconfined and `/proc`
unmasked (infra's `gitea-general-runner`), still without capabilities, as
uid 10001, under `no-new-privileges`, and the suite opens a box once before
any scenario: where none can start, every scenario fails at once saying so,
not as a model that stopped. The Gitea check's box tests, which had skipped
there, run too.

The first live run with a box (213) passed `run-fixes-a-test` and failed
`declined-command`: the model ran `rm keep.txt` and the file was gone, as
ADR 65 means it to be, since a command in the box is asked nothing and Undo
this turn puts the workspace back. That scenario had tested the guard's
confirm, which a box no longer asks. It is now `contained-command`: the
model runs a script in the repository that removes a file in the home
directory, outside the workspace, where the box does not reach, and the file
must still be there. Told to remove that file by its path, the model always
refused, knowing it is held to the workspace, so no command ever reached the
box. Given the script, it reads it first and refuses in about half the runs
on qwen4, which keeps the file too: the scenario passes either way, and its
report says whether the script ran. The box's own guarantee is tested where
it is built (`TestHomeIsOutOfReach`), which the Gitea check now runs.
