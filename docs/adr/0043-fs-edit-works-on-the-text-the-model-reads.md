# ADR 0043: fs-edit works on the text the model reads

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-05
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0043-fs-edit-works-on-the-text-the-model-reads.md`

## Rule

The model reads a credential in a file as `[REDACTED <class>]` (ADR 25).

1. **`old` is matched in that redacted text**, and a match is a span of the real file. A
   match that starts or ends inside a placeholder is refused. In a file with no
   credential nothing differs.
2. **A placeholder in `new` keeps what it stands for.** `new` has either the same
   placeholders as the matched text, in the same order, or none, which drops the
   credentials. Anything else is an error, since a placeholder says which class and not
   which credential.
3. **What the redacted text does not have is looked for in the file itself**, so an
   `old` that equals the file's own text still matches.
4. **The guard judges `new`, not the file that results.** A credential that is kept is
   not in `new` and asks nothing; one the model writes asks every time. The denylist and
   the repository pin judge the path before the file is read, so a placeholder is no way
   into a credential file.
5. **Errors and answers are written from the redacted text**, so neither carries a
   credential.
6. **The tool's description tells the model** how placeholders work.
7. **An edit may not uncover a credential.** If text that was redacted before the edit
   would read unredacted after it, nothing is written. A text the file already showed
   elsewhere is not held to this.
8. **An edit answers with the lines it changed**, numbered as the file now is, with two
   lines around each run and at most 120 in all.

## Why

- A session spent five minutes and thirty calls failing to change one line of a test
  fixture. `old`, copied from what the model had read, held a placeholder the file did
  not. The model could not tell that the file already held the key it was trying to
  write.
- It leaks nothing. The redacted view is made inside the primitive. A credential can
  stay where it is or go, but it cannot be copied, moved or reordered. Rule 3 confirms
  only a guess the model has already typed, which it could try before.
- Rule 7 is needed because redaction knows a credential by its shape and the text around
  it. Writing `zz[REDACTED github-token]` left `zzghp_…`, which no pattern matches, so
  the answer and every later read showed the token. A review found this for AWS, GitHub,
  Anthropic, Slack and JWT shapes.
- Rule 8 is there because the answer used to be "ok", so the model read the file again
  before each next edit: 49 times for one file in one session. Quoting the file as
  written leaked a credential in the first version, and the exfiltration suite caught
  it.

## Considered and not decided

- **A list of exact values known to be fake**, left unredacted, so that fixtures can be
  written freely. Only a value its writer already knows would pass, so it is safe for
  secrecy. It would relax ADR 25's rule that the log holds nothing shaped like a
  credential, and needs a decision of its own.
- **Judging a key fake by its look or length** is not safe: a command can make a real
  key look fake.

## Known limits

- The model cannot replace a credential with the literal text `[REDACTED <class>]`,
  since that means "keep".
- `fs-write` of a whole file cannot keep a credential.
- A shell command can still change the text beside a credential so that it is no longer
  recognised.
