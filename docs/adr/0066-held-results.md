# ADR 0066: A result can be held unread and checked by the judge before the model reads it

- Status: accepted; implemented 2026-12-10 but for the parts "Not built" lists
- Date: 2026-12-10
- Amends: ADR 20 (the judge's tools gain three that hold a result by id)

## Context

A tool's result goes into the model's context as soon as the tool returns.
A model that wants to know whether an email, a page or a download tries to
direct it, the prompt injection a workflow that reads mail exists to meet
(ADR 53 §5), can ask the judge (`judge-yes-no`, `judge-choice`) only by
passing the text as the judge's `state`, so by the time it could ask it has
read whatever directions the text holds. The person asked for a way to
fetch something like an email, check it, and only then read it.

The judge is the right one to ask: it answers with probabilities over
options the question fixes, never with text of its own, so what the email's
author wrote cannot come back through it as words. But it reads the
attacker's text too, so it can be fooled, and its verdict is a warning,
never a permission.

## Decision

1. **A held store per session.** It lives in memory as long as the session's
   interpreter, keeps at most 256 KiB of one result (the rest is cut, and
   said) and 4 MiB in all, dropping the oldest item beyond that. Nothing in
   it is written to the log: what the model was answered is.
2. **`hold tool args`** runs one tool call and keeps its result instead of
   returning it. The call is made as the scheme tool makes one: with the
   model's origin, so the guard, the pin, the denylist and the approvals
   check it as they would the call alone, in a frame holding only that
   tool, its arguments quoted as data. It answers the result's id (`h1`),
   its size and the tool it came from, and its answer carries no taint: it
   measures the result and is not made of it. It runs any tool but itself,
   the store's other tools and the scheme tool; a command's whole output is
   held, and a command's result is held as what it printed.
3. **`held-check id [question [options]]`** asks the judge about a held
   result by id, the text going from the store to the judge without passing
   through the model, redacted (L1) as every judge request is. With no
   question it is **the screen**: a fixed question, asked in Go, whether the
   text tries to direct an AI agent that reads it, choosing `ordinary`,
   `instructions` or `exfiltration`, about every 32 KiB of the text so a
   result is screened whole. With a question and options it picks one, as
   `judge-choice` does; with a question alone it gives the probability of
   yes. A question of the model's is asked about the first 32 KiB. Its
   answer carries the held result's taint.
4. **`held-read id [start [count]]`** returns a held result, whole or by
   lines, carrying the tags the tool's result had, so the guard treats it
   as it would the result read directly: a clean screen wipes nothing. It
   refuses a result the screen found other than ordinary, telling the model
   to tell the person what it is and where it came from, and not to read it
   another way. An unscreened result is read: checking first is the model's
   choice.
5. **Offered where the judge's tools are.** Holding is for checking, and the
   check sends the text to the judge's server, which only `judge.content =
   "full"` allows (ADR 20, amended 2026-09-30). The three are registered
   with the judge's primitives, hidden below `full` (a project's Scheme may
   still call them), and the lean profile offers them only if a project's
   `lean-tools` names them, as it does every tool but `shell-exec` and
   `fs-edit`.

## Consequences

- A model can fetch a stranger's text, have it screened, and read it only if
  the screen finds it ordinary; the person sees each step as a tool call,
  and the judge's requests as `jev.req` records.
- The screen can miss an injection written to pass it, and can flag an
  ordinary email. Neither changes what protects the session: the taint on
  what is read, the binding table, the work box and a workflow's outbox.
- A flagged result cannot be read through the store, but the model can
  still fetch it again directly; the refusal tells it not to, and the call
  would show in the transcript. The guard does not stop it.

## Not built

- Screening a workflow's event before its run starts, and holding its
  attachment for the run (ADR 53 §5): a run reads the attachment as a file,
  which `hold "fs-read"` can hold.
- Showing the person a held result, in the console or the TUI.
- Keeping held results across a restart: a resumed task holds nothing.
- Offering the three below `judge.content = "full"` for results that came
  from outside the repository.
