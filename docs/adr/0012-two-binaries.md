# ADR 0012: Two binaries, always

- Status: accepted
- Date: 2026-09-20

## Context
From week 5 nodwyn builds nodwyn. A broken working tree must never strand
development.

## Decision
`bin/nodwyn` is the working-tree build. `~/.local/bin/nodwyn-stable` is the last
promoted build. All development sessions run `nodwyn-stable`. nodwyn never edits
itself through the binary being edited.

## Consequences
- Editing the interpreter's own dispatch path (P6) is safe.
- Rollback is `mv nodwyn-stable.prev nodwyn-stable`.

## Amendment 2026-12-19: the installed binary is a package

The principle stands: nodwyn never edits itself through the binary being
edited. The second binary is no longer `~/.local/bin/nodwyn-stable`, made by
`make promote` (ADR 13): it is an installed release or package. Packages
built from every commit of main had replaced it on the computers it is
developed from (an Arch repository and a Homebrew tap), and no
`nodwyn-stable` was installed on either. Rollback is the previous package or
release.
