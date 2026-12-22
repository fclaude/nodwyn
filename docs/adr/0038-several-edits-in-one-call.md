# ADR 0038: fs-edit takes several edits to one file in one call

- Status: **accepted**, as it stands on 2026-12-22; its effect was never measured
- Date: 2026-10-03
- The full text, with its measurements and amendment:
  `git show 5c98baef:docs/adr/0038-several-edits-in-one-call.md`

## Rule

- **`fs-edit` takes either `old` and `new`, or `edits`**, a list of `{old, new,
  replace_all}` for one file. Both, or neither, is an error that says so. In Scheme the
  list form is `(fs-edit path "" "" #f edits)`.
- **All or nothing.** The edits apply in order, each to the text the one before left. If
  one fails, nothing is written and the error names it ("edit 2 of 3 failed").
- **One question, one diff, one kept version, one write**, whatever the number of
  edits.
- **The guard reads each edit's `new` as it reads a single one.** The fields of a list
  carry roles, so the search for credentials and the check on where text came from see
  every replacement. They do not read `old`, the text being replaced.
- An unknown field, a repeated one or a symbol for a key is an error and is not ignored,
  so that what is written is what the guard judged.
- A reply made only of reads runs them together (ADR 57). Edits and other writes run in
  order.

## Why

- In five sessions with Muse Spark 1.3, 332 of 429 `fs-edit` calls (77%) were a later
  edit to a file already edited, and the model never put two in one reply. Of 1,704
  replies, 128 held only another edit of the file just edited, each sending a median of
  117,000 prompt tokens, nearly all from the cache. That is the most batching could
  save. Qwen3.8 27B re-edited alone in under 2% of its replies.
- Without roles on the list's fields, a credential in a later edit's `new` was written
  without the question a single edit gets. Exfiltration scenario 017 holds this.

## Considered and rejected

- **A second editing tool, or a tool chosen for each model.** A model that ignores
  `edits` loses nothing. A choice for each model needs a benchmark showing that a family
  does clearly better with its own format.
- **A patch tool, or several files in one call.** The guard judges one path for each
  write: protected paths, the diff and the kept version. A patch over several files
  needs one answer for many paths and a rule for applying half of it. Its hunks also
  break when a file has drifted, which exact matching does not.
- **Treating the whole list as text to search for credentials.** Replacing a line that
  holds a fake key in a test would then ask, and an unattended run would refuse it.
- **`(fs-edit path edits)` in Scheme.** The guard reads roles by position, so the list
  would pass the credential search unread.

## Known limits

- One failing edit makes the model send the good ones again.
- `old` with `replace_all` and no `new` deletes every occurrence, because `new` became
  optional. None of 8,400 calls in the logs left it out.
- A benchmark comparing the two forms was planned and never run, so nothing shows how
  much `edits` saves or whether the prompt should push models to use it.
