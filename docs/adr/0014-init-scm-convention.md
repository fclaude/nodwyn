# ADR 0014: `.nodwyn/init.scm` convention

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0014-init-scm-convention.md`

## Rule

- A project can extend nodwyn with `.nodwyn/init.scm`. It is loaded as a session
  starts, after the prelude and the default loop and before the first message, so it
  can add tools (`register-tool`) and replace any part of the loop (ADR 26).
- **It runs only once a person has reviewed that exact version** (ADR 45). Until then
  it is skipped, and the session says so.
- Its tools are made from the host's primitives, and every call they make crosses the
  guard. While it loads nobody is there to answer, so a question is answered no.
- This repository's `init.scm` loads its tools from `dev/*.scm`. Its check, `validate`,
  is defined in `init.scm` itself: a session must not be able to change, unasked, the
  check it is judged by.

**`grep-repo`, this repository's search, reads Perl-compatible expressions** and says
so when nothing matched, naming the pattern and the files. It searches tracked files
only.

## Why

- A repository needs tools of its own, and they must not be a way round the guard.
- The tool list is part of what the provider caches, so it is fixed before the first
  message (ADR 9).
- `grep-repo` once ran basic expressions, where `a|b` is three characters, and answered
  no match with `exit 1`. All 248 of its searches with an alternation between
  2026-09-30 and 2026-10-05 came back empty, though 222 of them match with the present
  syntax. Models took the silence for an answer, and one false "verified by grep"
  reached main.
- It stays on tracked files because it runs through the shell: untracked ones could
  include a `.env` that the file tools refuse. `index-grep` searches those files and
  skips the refused ones.

## When it changed

- 2026-10-05: `grep-repo` reads Perl-compatible expressions and says when nothing
  matched.
