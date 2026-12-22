# ADR 0011: Terminal stack

- Status: **retired** 2026-12-19, with the terminal client it was for (ADR 67)
- Date: 2026-09-20

The full-screen terminal client was built on bubbletea, bubbles and lipgloss, kept
to its own package. What is left of the Charm libraries is the terminal emulator
behind the model's terminal (ADR 48), which the boundary lint keeps out of the core.

The full text: `git show 5872c3d1:docs/adr/0011-terminal-stack.md`.
