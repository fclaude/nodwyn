# ADR 0068: One current reference, and history kept as history

- Status: accepted
- Date: 2026-12-19

## Context

A review of the repository on 2026-12-19 counted about a dozen documents one
change could be asked to keep in step: the manual, `docs/reference.md`,
`SPEC.md`, `plan.md`, `docs/maintenance-review.md`, `docs/clients.md`, the
protocol, the Scheme reference, the site guide, two books and the ADRs. Some
said different things: `plan.md` still began "Where it stands (2026-10-18)";
`docs/reference.md` still said responses were buffered until complete, that
a command went to the judge first, and that a confirm was answered Y/T/A/N,
none of which had been true for weeks; there were four package maps. ADR 32
had grown to 3,152 lines and 64 amendments, and 49 commits since November had
touched exactly one ADR, as a changelog would.

## Decision

- `docs/manual.md` is the one current reference for what nodwyn does and how
  to read its code. `docs/reference.md` is merged into it: its package map by
  responsibility (Part 1, "Packages by responsibility"), its command and make
  lists ("Commands at a glance") and its limits ("Limits on a task"). What it
  repeated of the manual, `docs/browser.md` and `docs/runs.md`, and what was
  stale, is dropped.
- `SPEC.md` (the v0 architecture spec), `plan.md` (the build plan) and
  `docs/maintenance-review.md` move to `docs/history/`, kept as they were
  written, with a README saying what superseded each. The invariants SPEC
  listed are in the manual's table of the tests that hold them.
- `docs/rules.md` is the rules in force on one page: what asks, what is
  refused, keys, models, phones and runs, each with the ADR that says why. It
  is short enough to be read whole.
- An ADR says what is true now, and is edited in place. Until 2026-12-21 a
  change was appended as a dated amendment: 437 of them had grown to 63% of
  the records' 201,000 words, and to learn today's rule on approving commands
  (ADR 17) one read 25 to find that no approval is left. Git keeps the text
  before, so a record keeps only what a later change needs: the rule, the
  reason, what was tried and dropped, and the limits. The records written
  before are folded in as they are changed; ADR 32 was the first.
- A change that decides nothing says why in its commit message and touches no
  ADR (AGENTS.md).
- The books' primitive table, `docs/book/source/primitives.tex`, is generated
  from the primitives the sessions register, with their doc strings
  (`TestTheBooksPrimitiveTableIsCurrent`, and `-update-primitives` to rewrite
  it). It was written by hand at first, for better wording, which the owner
  gave up so that a primitive is described once, in `docs/scheme.md`.

## Consequences

- A change's documentation is the manual, `docs/clients.md` when a client's
  abilities change, the protocol or Scheme reference when those change, and
  the books where they describe it; `docs/history/` is never one of them.
- The site lists the history documents under History.
