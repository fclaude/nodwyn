# ADR 0012: Two binaries, always

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0012-two-binaries.md`

## Rule

nodwyn never edits itself through the binary being edited. `bin/nodwyn` is the build of
the working tree, for testing a change. The work is done with an installed release or
package, and going back means installing the one before.

## Why

nodwyn is used to build nodwyn, and a broken working tree must never leave its author
without a tool to repair it.

## Tried and dropped

- **`~/.local/bin/nodwyn-stable`, made by `make promote`** (ADR 13). Packages built from
  every commit of main had replaced it on the computers nodwyn is developed from.

## Known limits

It is a habit, not a check: nothing stops a session started from `bin/nodwyn`.

## When it changed

- 2026-12-19: the second binary is a release or a package, not `nodwyn-stable`.
