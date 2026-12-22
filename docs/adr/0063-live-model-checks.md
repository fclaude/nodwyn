# ADR 0063: Live model checks on the private runner

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-11-22
- The full text, with its amendments: `git show 5c98baef:docs/adr/0063-live-model-checks.md`

## Rule

1. **A live suite, behind the `live` build tag** (`test/live`). It builds nodwyn from the
   tree and drives the program as a person or a script does. The tag keeps it out of
   `make test`, `validate` and every ordinary `go` command.
2. **It runs on the Gitea runner only**, or where someone types `make live`. GitHub never
   reads `.gitea/workflows`.
3. **The endpoint is the runner's.** Its address and key are Gitea secrets; its provider,
   models and dialect are variables. Nothing in the repository names them, and the
   workflows do nothing until they are set.
4. **What the suite keeps never names the endpoint.** nodwyn talks to a recording proxy on
   127.0.0.1, so its configuration and logs hold only that address. The key is in a
   keychain made for the scenario and deleted with it. Reports have the address, its
   host and the key replaced.
5. **A scenario checks what was done, not how it was worded**: the files, the session's
   log and what went through the proxy. Another model, or a better answer, does not
   fail it.
6. **Each run writes a report**, with the scrubbed log of any scenario that failed.
7. **Two tiers.** The core tier covers a chat, a run, a limit, a schedule and a planted
   key. The extended one adds a model led to misbehave, and longer work: compaction,
   `AGENTS.md`, landing a worktree.
8. **It runs once for each model** in `NODWYN_LIVE_MODELS`, one after the other, since one
   GPU holds one at a time.
9. **A pass can release.** On Sunday, Monday, Tuesday and Friday the extended tier runs
   on `main`, and a model that fails gets a second run. When every model has passed one
   whole run, `scripts/release-after-live.py` starts GitHub's release (ADR 42) with the
   next patch version, if GitHub's `main` is the commit tested and has something new.
   With nothing to release, only Monday's runs. On the other three mornings the tier
   runs once, if `main` has a commit from the last day.
10. **It needs a work box** (ADR 65). The suite opens one first, and where none can start
    every scenario fails at once and says so.

## Why

- Every other test uses fakes, which keeps them free and repeatable. Nothing then showed
  that nodwyn works with a real model's calls, streams and refusals.
- The endpoint is on a private network, so neither its address nor its key can be in the
  public history or on GitHub's runners.
- Two models tell a fault in nodwyn, which both show, from one model's habit, which
  one shows.
- The second run came after five runs on both models: one passed every scenario each time
  and the other passed whole once. A weekly release on one run depended on chance.
- The runner's container refused the namespaces a box is made of. Every command was
  refused, one scenario failed as if the model had stopped, and another passed whatever
  the model did. The container now allows them, still without capabilities.

## Tried and dropped

- **A scenario that a declined command does not run**: a box asks about no command, so the
  model deleted the file, as ADR 65 means it to. `contained-command` replaced it: a
  script tries to remove a file outside the workspace, and the file must still be there.
  The model refuses to run it about half the time, which passes too; the report says
  which happened.

## Known limits

- A model can fail a scenario for a reason that is not nodwyn's. The kept log says which.
- Each run costs what the endpoint charges.
- Not built: scenarios for connected tools, for the console in a browser, and for the
  judge against a real endpoint.
- Starting a release needs a GitHub token limited to this repository's Actions, kept as a
  Gitea secret.

## When it changed

- 2026-11-22: the two tiers and the releases, the same day.
- 2026-11-23: four release mornings, and a second run.
- 2026-12-16: the runner can make work boxes, and the suite wants one.
