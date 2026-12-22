# ADR 0007: Scheme scope: written from scratch, documented first

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0007-scheme-scope.md`

## Rule

- **The language is Brote**, an interpreter of its own in `github.com/fclaude/brote`.
  A change to the language (a form, a builtin, the reader, the primitive table) is made
  and tested there, then pinned in `go.mod`. nodwyn keeps the host's primitives, the
  guard, credentials and the loop.
- **The language is documented before it is built.** Brote's `docs/scheme.md` is the
  contract, with a list of what is left out, and its tests fail on a builtin with no
  entry. `docs/scheme.md` here keeps a copy of those sections so that it reads whole;
  where they differ, Brote's wins. A session's own primitives must be documented there
  too (`TestSessionPrimitivesAreDocumented`).
- **nodwyn, and Raulí, the browser it links (ADR 62), ask for the same Brote**, now
  v0.9.1. A module that needs both gets the newer one in any case.
- **Loading Scheme cannot change how evaluation works.** It can add to the primitive
  table and define macros. A macro only rewrites code: it cannot take the name of a
  special form, and what it expands to crosses the guard one primitive at a time.
- **The model's `scheme` tool runs in an environment of its own**, so what a program
  defines ends with it. Only the person's own code, `init.scm` or `:eval`, defines
  something for the session.
- **Nesting is bounded** at 10,000 (`scheme.MaxDepth`), in evaluation, the reader, the
  printer, `equal?` and `json-emit`. Past it there is an ordinary error, which a
  program can catch. Tail calls do not count. A file cannot load itself.
- **Provenance follows a value** through string ports, characters, copies and
  `set-car!`. Only a predicate or a measurement drops it.
- **Left out**: `call/cc` and `dynamic-wind`. Brote's tasks, channels, promises and
  `std` library exist but are not given to a session, so `delay` is an error. No
  program reads the terminal's or the daemon's input: the current input port is empty.

## Why

- Every effect goes through one surface, so the language stays small enough to know
  what can cross it. The model writes this Scheme from its documentation.
- A module of its own lets the Coigüe editor embed the same interpreter. It is public,
  so a stock Go environment builds nodwyn.
- Without a bound on depth, a runaway recursion grew the Go stack to its limit of a
  gigabyte and ended the daemon, with every session in it. A nested evaluation takes one
  to five kilobytes, measured, so the bound costs about 50 MB.

## Tried and dropped

- **No macros.** They were left out to keep evaluation fixed. A macro that only rewrites
  code does not touch it, and Brote's records and `let-values` are macros.
- **Pairs that cannot change.** `set-car!` and `set-cdr!` came with Brote v0.9.1, for a
  program running alone, and can never make a list hold itself.
- **A fingerprint of the kernel**, a hash that was said to show that loading code
  changed nothing. No Scheme code reached what it hashed, so it passed by construction.
  Brote's conformance tests hold the meaning of the language.

## Known limits

- The macros are not fully hygienic: a name a template only refers to means what it
  means where the macro is used.
- The language sections exist twice, and copies drift.
- Brote's Go interface still carries what only nodwyn needs. Narrowing it waits for a
  second host to show which parts it uses.

## When it changed

- 2026-10-16: the fingerprint was removed, and nesting was bounded.
- 2026-10-22: the interpreter moved to Brote, with no change in behaviour.
- 2026-11-08: Brote v0.9.1, with macros and pairs that can change, and the `scheme`
  tool's own environment as the limit on what a program defines.
