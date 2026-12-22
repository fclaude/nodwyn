# ADR 0036: A repository's AGENTS.md joins the system prompt

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-02
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0036-agents-md-in-the-system-prompt.md`

## Rule

- **The repository's instructions are in every system prompt**, the lean one included.
  They come from `AGENTS.md` at the root, else `agents.md`, else `CLAUDE.md`, and the
  text says so when it is the last.
- **The order of authority is said in the prompt.** The request wins over the
  repository's instructions, and those win over the person's own. The agent's notes come
  after, as leads to check.
- **The person can keep instructions for every repository** in `AGENTS.md` in nodwyn's
  configuration directory.
- **Files below the root are named, not carried.** The prompt lists up to 20
  `AGENTS.md` files, looking four folders deep and skipping hidden and vendored folders,
  and tells the model to read the one for a folder before changing files there.
- **They are read once, when the session starts**, so the prompt stays one prefix for
  the provider's cache (ADR 9). An edit shows in the next session.
- **The file is treated as a stranger's.** It is read only as a regular file inside the
  root once links are followed, and only if the credential denylist passes both its name
  and its target's. A link to a key elsewhere reads as no file. The text is redacted and
  cut at 32 KiB, with a line saying that the rest can be read with `fs-read`. The
  person's own file is capped and redacted too.
- No setting turns it off. A project redefines `(project-instructions-section)` in
  `.nodwyn/init.scm`.

## Why

- Neither the working rules, which are the same everywhere, nor the notes, which the
  agent writes for itself, are the maintainers' word. In one change to the console the
  model ran Go tests for four turns while the browser check for that page sat in
  `test/browser`, and nothing it was given said so.
- `AGENTS.md` is the convention other coding agents read, and repositories written for
  Claude Code use `CLAUDE.md`.
- The file is text for the model, not policy. If it says to send something somewhere,
  that still meets the guard, the bindings and the questions.
- Nested files are only named because a large repository may have dozens, and most tasks
  touch one folder.
- The person's own file needs no such suspicion: no repository and no model writes the
  configuration directory. It is still redacted, since it goes to the model with every
  request.
- In the lean prompt it comes last, so the fixed part stays cached. On 64 benchmark runs
  its effect was within noise (ADR 32). It is kept because it is the repository
  speaking, not the harness.

## Known limits

- A long `AGENTS.md` lengthens every request of every session there.
- The lean prompt does not carry the agent's notes, which are not the maintainers' word.

## When it changed

- 2026-12-19: `CLAUDE.md` is read when there is no `AGENTS.md`, nested files are named,
  and the person has a file of their own.
