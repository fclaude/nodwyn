# ADR 0019: The judge sees content, never secrets

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-21
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0019-jev-sees-content-never-secrets.md`

The judge is an outside service that answers typed questions about a text: yes or
no, a choice, a score. It was called Jev, after the first one nodwyn used, and the
log still says `jev.req`. It is a tool a program may call, off until one is set up.
Which service it is, and how a task chooses one, are ADR 46 and ADR 47.

## Rule

1. **A question to the judge is text leaving the computer**, and is guarded as such.
   The judge's key is bound to its host like any other key, and every string sent is
   redacted first: the text judged, the question, and the levels or options (ADR 20).
2. **A recognised secret never reaches the judge.** Its place is taken by a marker
   naming the kind of key. The secrets in the folder's `.env` and other credential
   files count, as they do in what the model reads.
3. **What the judge may be used for is the person's setting**, `judge.content` in
   their own `config.toml`, for the whole computer:

   | Level | What it allows |
   |---|---|
   | `none` | There is no judge |
   | `plan` (the default) | Only Scheme may ask: the project's or the person's |
   | `plan+summaries` | The same as `plan`. It is reserved, and Settings does not offer it |
   | `full` | The model may ask too, with text it chooses |

4. **Every question is logged** as `jev.req`: who asked, the level, the size, a hash
   of what was sent, what was redacted, the answer and what it used. The text itself
   is not in the record.
5. **The judge controls nothing.** Its answer goes back to the program that asked
   (ADR 46).

## Why

The first rule was that the judge never sees content. That was too strict: whether a
plan answers a request cannot be judged without both texts. The judge promises
nothing about what it keeps, so a secret that reaches it has leaked. That is a concern
about secret values, and redaction is what protects them.

`full` is for the whole computer, and only the person sets it. A switch in the
repository's `.nodwyn/allow.toml` would be written by whoever can commit to it, a
stranger's clone included, and a switch that widens what leaves the computer is the
last thing a clone should carry (ADR 45).

## Tried and dropped

- **A sanitiser for the judge alone.** The ordinary redaction does the same work.
- **The judge answering commands and new hosts for the person** (2026-10-01 to
  2026-12-19). Of 19 commands it was asked about in three chats, 15 went to the
  person anyway, who allowed every one they answered.
- **The judge saying whether a request needs a plan** (to 2026-12-19). It took
  questions for changes: two sessions asked to review the settings rewrote documents
  for a person who wanted an answer.

## Known limits

- The level is not a filter. Below `full` the model is not offered the judge, but
  Scheme may send it any text, and the level is only written in the log.
- Redaction finds keys of known shapes and the secrets in the folder's own credential
  files (ADR 65). It does not find an encoded key or one of an unknown shape.
- With `full` set, every project on the computer is included, private code too. A
  setting for one folder, kept in the person's `workspaces.toml`, was considered and
  is not built. A folder with a label has no judge at all (ADR 71).
