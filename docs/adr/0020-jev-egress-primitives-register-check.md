# ADR 0020: The judge is asked through egress primitives; register-check

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-21
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0020-jev-egress-primitives-register-check.md`

## Rule

1. **The judge is asked only through Scheme primitives**: `judge-yes-no`,
   `judge-score`, `judge-choice`, and `held-check` for a held result (ADR 66). No
   Go client stands beside them.
2. **The guard treats them as any call that sends something out.** Each declares the
   judge's host, `POST`, the bearer header and the class of the judge's key, so the
   binding table is checked against what is really sent. With no binding the call is
   refused. Every text given is a payload: the guard searches it for
   keys, and the handler redacts it before sending. Go looks the key up; no
   Scheme and no model holds it.
3. **A project's or the person's Scheme may wrap them in a tool.** The model can then
   call that tool at any level of `judge.content`, because which tools ask the judge
   is decided by whoever writes the Scheme. The inner call is guarded as it would be
   alone. The level decides only whether the model is offered the primitives
   themselves, which it is at `full` (ADR 19).
4. **`register-check` adds a rule to the guard from Scheme, and can only tighten.**
   `(register-check NAME VERDICT PREDICATE)` takes `"deny"` or `"confirm"`, never
   `"allow"`. The strictest answer among the checks wins, so a rule added this way
   cannot undo a refusal. A predicate that fails counts as a refusal. The model is not
   offered it and cannot call it.
5. **A request to a model is not one of these calls.** It is made by the Go loop and
   logged as `llm.req` and `llm.resp`. It has checks of its own: its key is sent only
   where it is bound, looked up on every request (ADR 27), and a labelled folder's
   content goes only to models with the label (ADR 71).

## Why

A client the loop called directly would have been a second way out, past the guard,
the bindings and the log. As a primitive, a question gets all three with nothing
written specially for it.

Without `register-check`, a person who wants a stricter guard has to change Go. It
must not become a way to loosen the guard, since a repository's Scheme can call it
once trusted.

## Tried and dropped

- **A key's handle as the first argument.** The model could never pass one, since a
  handle cannot come from JSON, so for a while there was a second set of primitives
  for the model. The handle protected nothing: any code but the model's could look one
  up, and the guard checks each call whoever makes it (ADR 46).
- **Bindings that named only the key and the host.** Until the primitives declared
  their method and position, a row that allowed only `GET`, or a key in the query,
  also let the judge's `POST` through.
- **Levels and options sent without redaction.** They were not marked as payloads, so
  neither the guard nor the handler read them.

## Known limits

- A tool someone writes in Scheme can send the judge any text it can read.
- Predicates run one at a time across a session.

## When it changed

- 2026-09-30: the model got judge tools that carry no handle, offered only at `full`
  and when the judge's key is stored as the task starts, and every argument became a
  payload.
