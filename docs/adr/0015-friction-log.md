# ADR 0015: Friction log

- Status: accepted
- Date: 2026-09-20

## Context
The TUI (P9) and memory (P10) should be built from observed need, not guessed
need.

## Decision
When `nodwyn-stable` gets in the way, hand-edit *and* add one line to
`docs/friction.md`. The file is reviewed at every promotion; its top items
are the backlog for the front-ends and memory work.

## Consequences
- Real data replaces speculation about UI and context-management features.

## Amendment 2026-12-19: retired

The log had no entry after 2026-10-23 and its review rode on promotion,
which is retired (ADR 13, amended 2026-12-19). `docs/friction.md` is
deleted, with `session.friction`, the RPC method that read it, which no
client called, and its `inspection.result` event. Its history stays in git;
what gets in the way now goes to an issue or straight into a change.
