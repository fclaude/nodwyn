# ADR 0025: Log-derived ingress redaction

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-22
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0025-ingress-redaction.md`

## Rule

**Everything a model reads comes from the session's log, and is redacted on its way into
it.** `Session.Record` is the one way in. It redacts, writes, and passes on only the
redacted copy, to the window the model is sent and to every client. The log writer
looks for known shapes once more, for callers that do not come through a session. A
`redact.event` says what class was removed and where, never the value.

**What is recognised:**

- credentials of known shapes: Anthropic, OpenAI, GitHub, AWS and Slack keys, JWTs and
  PEM blocks, also where punctuation joins them to the text around them;
- the secret values in the workspace's own credential files (`.env` and its like), read
  again at each turn. A command in the box may read such a file, since programs need it,
  and its output is where the values are removed
  ([ADR 65](0065-work-runs-in-boxes.md)).

JSON is decoded before it is scanned, tool arguments and results within it too. If two
keys of an object become the same once redacted, the record is refused.

**No setting weakens this.** The allowlists in `[policy.l1]` apply to what the guard
checks and to what the judge is sent, not to what enters the log. A string that is only
random-looking is not redacted.

**Tools run on the original values.** The guard and the tools see the arguments as the
model wrote them, so their checks still mean something. Only the recorded and displayed
copies are redacted. `fs-edit` can change a line with a credential in it by its
placeholder, and the credential stays in the file
([ADR 43](0043-fs-edit-works-on-the-text-the-model-reads.md)).

**A reply is shown as it arrives, but only what cannot be part of a secret still
arriving.** nodwyn holds back at least the last 256 bytes and cuts only at whitespace,
never inside a PEM block that has not ended or inside a known value. The recorded reply,
redacted whole, then replaces what was shown.

**The guard judges every credential in what is sent**, not the first. All must be bound
for the destination.

**A range of a file that cuts a PEM block** gives each line of the block as a
placeholder, and the lines keep their numbers.

**A request with a key that fails to send** is reported by its scheme, host and path,
never its query, since a key in a query need not have a shape anyone recognises.

## Why

- A second, separate context would make replay unreliable, and would be a second place
  to forget redaction. One way in is one place to check.
- Scanning JSON as raw text misses a key written with escapes, and a PEM block whose
  newlines are escaped.
- A credential can be split anywhere between two fragments of a stream. Replies were
  therefore held until complete, and a long one showed nothing until its end. No known
  shape holds whitespace except a PEM block, which is held whole, so a piece cut at
  whitespace holds each secret whole or not at all.
- A full stop or a slash beside a key once hid it: `The bucket key is AKIA….` was
  neither redacted nor checked. A shape is now looked for between the separators it
  cannot hold itself, so that paths, versions and base64 are not taken for keys.
- The findings were once listed blocks first. A `.env` with an AWS key above a private
  key crashed the redactor, and judging only one finding let a key that was allowed at a
  host take another along with it.
- `fs-read` sends a model to ranges for a long file, and a range inside a private key had
  no BEGIN or END line to recognise it by.

## Tried and dropped

- Holding every reply until it was complete (to 2026-12-19): replaced by the held-back
  tail.
- Matching a shape only against a whole run of characters: punctuation hid keys.

## Known limits

- It recognises shapes and the values in credential files, not every secret. An unknown
  password, an encoded key, a key joined to a letter or digit (`AKIA…x`), or one after a
  separator its own shape holds (`my_ghp_…`) is missed.
- A long command output is cut in the middle, and a PEM block cut there may keep some of
  its lines.
- An image is not text and is never redacted
  ([ADR 22](0022-cowork-workspaces-attachments-mcp.md)).
- `docs/sk-` followed by twenty letters or digits is taken for a key.
- Logs written before a rule existed are not rewritten.
- `nodwyn eval` and `nodwyn repl` are outside this: they are the person's own
  interpreter, and no model reads them.
- Replies from Anthropic's Messages API and from chat completions still show only when
  complete. Streaming them is not built.
- A server that repeats the request's query in its answer can show a key placed there.
  The binding chose a server that sees the key.

## When it changed

- 2026-10-05: keys joined by punctuation are found, findings come in order, and the guard
  judges all of them.
- 2026-10-16: a failed request's error names no query.
- 2026-11-21: a range that cuts a PEM block hides its lines.
- 2026-12-19: replies stream, redacted piece by piece, and the values in `.env` files are
  redacted.
