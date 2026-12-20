# ADR 0011: Terminal stack

- Status: accepted
- Date: 2026-09-20

## Context
SPEC names "bubbletea + crossterm". crossterm is a Rust crate.

## Decision
bubbletea + bubbles + lipgloss, confined to `internal/frontend/tui`. bubbletea
owns the terminal in Go; nothing is missing.

## Consequences
- The boundary lint (ADR 10) keeps charmbracelet packages out of the core.

## Amendment 2026-12-19: no client is left

The full-screen terminal client was removed (ADR 67), and bubbletea, bubbles
and lipgloss with it. The Charm packages left are the terminal emulator the
experimental terminal uses (ADR 48), still kept out of the core by the
boundary lint.
