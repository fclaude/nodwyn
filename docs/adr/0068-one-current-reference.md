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
- An ADR amendment records a decision. A change that decides nothing says
  why in its commit message and touches no ADR (AGENTS.md).

The books' primitive tables were left hand-written at first, since their
entries were written descriptions and generating them would replace those
with the primitives' doc strings (see the amendment below).

## Consequences

- A change's documentation is the manual, `docs/clients.md` when a client's
  abilities change, the protocol or Scheme reference when those change, and
  the books where they describe it; `docs/history/` is never one of them.
- The site lists the history documents under History.

## Amendment 2026-12-19: the books' primitive table is generated

The owner accepted losing the books' own wording for the primitives. Both
books now include one table, `docs/book/source/primitives.tex`, made from
the primitives the sessions register, each with its parameters and its doc
string (`TestTheBooksPrimitiveTableIsCurrent` in
`internal/core/primtable_test.go`; `-update-primitives` rewrites it, and the
test fails while it is stale, as the protocol schema's does). Its sessions
have every switch on that registers more primitives: the judge and the held
store, the terminal, the browser, a keychain with a Google credential, a
worktree of a git repository with titles, a data directory, and a session
nobody approves for the lean tools; `shell-ps` and `browser-upload`, which
need a work box not every machine can make, are named in a sentence beside
it instead, so the table is the same wherever it is made. The builtins keep
their own section. A new primitive is now written once by hand, in
`docs/scheme.md`, which `TestSessionPrimitivesAreDocumented` checks against
the code. validate's "primitive tables" check, which looked for a new
primitive in the two hand-written tables, is removed with them
(`TestNewPrimitivesAreInTheTables`, `scripts/validate/prims.go`): the golden
test, which `make accept` runs, fails first.
