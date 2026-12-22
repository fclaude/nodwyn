# ADR 0066: A result can be held unread and checked by the judge before the model reads it

- Status: **accepted, experimental and off by default**, as it stands on 2026-12-22
- Date: 2026-12-10
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0066-held-results.md`

## Rule

Three tools exist only with `[experimental] held = true` in `config.toml` and when a
judge can be asked. The model is offered them where it is offered the judge's own
tools: at `judge.content = "full"` ([ADR 20](0020-jev-egress-primitives-register-check.md)).
A session nobody answers gets them only if the project's `lean-tools` names them. With
the switch on, a project's Scheme may call them at lower levels.

1. **The store** is the session's, in memory. It keeps at most 256 KiB of one result
   (the rest is cut, and said) and 4 MiB in all, dropping the oldest. The log has what
   the model was told, not what was held.
2. **`hold`** runs one tool call and keeps its result, answering only an id, a size and
   the tool. The guard and the approvals check the call as they would the call alone.
   It runs any tool but the three and `scheme`.
3. **`held-check`** sends the held text to the judge, redacted, without the model
   seeing it. With no question it is the screen: a fixed question, asked about every
   32 KiB, whether the text tries to direct an agent that reads it. The answer is
   `ordinary`, `instructions` or `exfiltration`. A question of the model's own is
   asked about the first 32 KiB.
4. **`held-read`** returns the text with the marks of its origin that it always had. It
   refuses a result the screen flagged, and tells the model to tell the person. An
   unscreened result is read: checking first is the model's choice.
5. **The host has no policy on screening.** What to hold and check is the model's
   choice, or the project's Scheme. `docs/scheme.md` has an example,
   `screened-read`.

## Why

- A tool's result enters the model's context as soon as the tool returns. A model that
  asks the judge about an email has by then read whatever directions the email holds.
- The judge answers with a choice among fixed options, so the email's author cannot
  pass words back through it.
- The judge reads the attacker's text too and can be fooled. Its verdict is a warning,
  never a permission, so a clean screen removes no mark from the text.
- They are off because nothing in the prompts asks for them and no session log had a
  call to one, while every request of a judged session carried their descriptions.
  They stay off until a measurement shows a task they change.

## Tried and dropped

- **Screening everything from outside automatically**: the owner decided against it. A
  project that wants it writes it in Scheme.

## Known limits

- The screen can miss an injection written to pass it, and can flag an ordinary email.
  What protects the session is unchanged: the marks on what is read, the bindings and
  the work box.
- The model can fetch a flagged text again directly. The refusal tells it not to, and
  the call would show in the transcript, but the guard does not stop it.
- A resumed task holds nothing.
- Not built: showing the person a held result, and offering the tools below `full` for
  text that came from outside the repository.

## When it changed

- 2026-12-10: screening is chosen in Scheme, never by the host.
- 2026-12-19: experimental, and off.
