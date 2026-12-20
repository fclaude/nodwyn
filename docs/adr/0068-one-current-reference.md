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

Not built: generating the primitive tables of `docs/scheme.md` and both
books from the code. The books' tables are written descriptions, not the
primitives' doc strings, and generating them would lose that; validate's
"primitive tables" check still asks for a new primitive in both.

## Consequences

- A change's documentation is the manual, `docs/clients.md` when a client's
  abilities change, the protocol or Scheme reference when those change, and
  the books where they describe it; `docs/history/` is never one of them.
- The site lists the history documents under History.
