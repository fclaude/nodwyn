# ADR 0057: A batch of read-only calls runs together

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-27
- The full text, with its amendment: `git show 5c98baef:docs/adr/0057-read-only-calls-run-together.md`

## Rule

1. **Which batches.** `run-tools` runs a reply's calls together, at most 8 at once, when
   there are two or more, no two are the same call, and every one is in `readOnlyTools`
   (`internal/loop/batch.go`): `fs-read`, `fs-list`, `fs-find`, `index-grep`,
   `git-status`, `git-diff`, `git-head`. Any other batch runs in order. A tool joins that
   list only if it writes nothing, an index included.
2. **A repeated call runs in order.** The progress guard stops a turn at the fourth
   identical call with the rest unrun (ADR 18), and calls already running cannot be unrun.
3. **Budget first.** A tool call is reserved for each, in order, before any starts. A
   limit in the middle runs those that fit and answers the rest as not executed. The
   stop would cancel them too, so `budget.Turn.Hold` holds it back until they finish.
4. **Recorded in order.** The log holds every call, then the results in the order of the
   calls, whichever finished first. The progress guard counts them in that order.
5. **A call that ran has its real result**, whatever happens to its neighbours. A failure
   stops none of the others. On cancellation, a call in progress is recorded as
   interrupted and one that never began as not executed.
6. **Shared state is locked.** `budget.Turn` has a lock. Checkers a project wrote in
   Scheme share one across the guard, since the variables they use can change; the Go
   checks and the reads still run together.
7. **Clients pair a result with its call by id**, not with the last call. A guard decision
   carries no call id, so it goes to the first call of that tool without one.

## Why

- Models often ask for several reads at once, and none depends on another. In order, a
  search over a large tree held up everything beside it; now a reply takes as long as its
  slowest read.
- A command or a write must keep its place, because the next call may depend on it.
- A connected tool's read-only hint is only its server's claim, and a tool defined in
  Scheme may do anything, so neither is in the list. `index-search` writes the index it
  searches.

## Not built

- A read-only flag that a primitive declares: it needs a change to Brote, so the list is
  by name.
- Running independent commands together, or a read beside a write to another file: the
  loop cannot see what depends on what.
- Answering several questions at once: a client that shows one shows them in turn.
