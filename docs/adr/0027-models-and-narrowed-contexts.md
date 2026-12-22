# ADR 0027: Configured models and narrowed contexts

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-26
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0027-models-and-narrowed-contexts.md`

## Rule

**Models are configured by the person**

- A strategy asks a configured model by name, `(model-turn "NAME")`, or the task's own
  model with `(model-turn)`. A model is `[control]`, the default, or a `[models.NAME]`.
  Several models can share a `[servers.NAME]`, which holds the provider, address and
  key; a model that names a server and also sets one of those is refused.
- Models and servers are written only in the person's own configuration. Each is a
  place text can go, so neither a project nor a model can add one.
- A model's key is added to each request, and only if it is bound to that host, method
  and position. The check runs on every request, so a changed binding counts at once,
  and it is logged as `egress.check`. Scheme, the provider's code and the log never see
  the key.
- There is no built-in default model. A task without one opens, so that its log can be
  read and Scheme evaluated, and its first request fails with what to add.
- An attached image goes only to the host the person confirmed it for. A request to a
  model elsewhere carries a line saying the image is not for it (ADR 22).

**A strategy chooses what a model sees**

- `(narrow-context system)` starts a fresh context: the model sees that system prompt
  and only what follows. Contexts can be nested. `(fold-context)` ends the innermost
  and leaves its work out of every later window. `(widen)` ends them all and shows
  everything that happened inside.
- Calls that were waiting when a context opened wait until it folds.
  `(answer-call call text)` answers one with the strategy's own text, which is how a
  tool can be answered by a sub-agent. `(widen)` is refused while a context holds such
  calls, and a turn that ends inside one folds it and answers them as not run, so a call
  always has a result.
- A narrowing marked lasting is still in force at the next message. Compaction uses it,
  so a long conversation goes on from its note.
- Each step is an event in the log, so a replay rebuilds every request, whichever model
  it went to. Nothing is removed from the log.

**A task's model may hand work to others**

- A model may have labels, the person's words for what it is good for. A strategy finds
  models by label (`model-names`), and a task's model chooses its helper by them, since
  a name may change.
- The `delegate` tool exists only in a task that has models to hand work to. In an
  ordinary folder those are the ones ticked as the task opened, none unless ticked. In a
  folder with a label they are every other model that carries it, with nothing to tick
  (ADR 71). Any other name is refused, whatever the model asks for.
- A helper sees only the task it is given. It has the tools its caller has except
  `delegate`, so it cannot pass the work on. If it fails, the call is answered with
  the error and the task goes on.
- Helpers are chosen by the person: on this computer or on a device signed in with
  their passkey, never by a device that only answers, nor by a project's files.

## Why

A strategy should be able to plan on one model, give the work to another, and move to
a stronger one if it goes wrong. Two things prevented that: only one model could be
asked, and any model asked got the whole conversation. With both removed, routing is
Scheme a person can write, and the core has no routing rule of its own
(`TestUserlandRouteImplementation`).

Folding was added because widening shows a caller everything its sub-agent did.

Configuring a model is consent that a strategy may send it text. Letting the *model*
choose where work goes is more than that, so it needs consent for each task, or a
label on the folder. The tool's description lists no models, because the tool list is
fixed for the task (ADR 9): calling it with an empty task lists them, with their labels
as they are then.

## Tried and dropped

- **Narrowings that always ended at the next message.** A compaction lasted one turn:
  the next message brought the whole conversation back and threw the note away.
- **A `subagent` label that made a model available to every task.** A label says what a
  model is good for, not that every task may send it work.
- **An address and key in every model's table.** A new key meant finding each one. A
  model may still give its own.
- **One person's own server as the default model.** Nobody else could reach it.

## Known limits

- A task's helpers cannot be changed after it opens, since the tool list is fixed. One
  opened with none never gets the tool.
- The default model cannot be ticked as a helper in the console for a task that is on
  another model.
- Line mode and `nodwyn run` have no way to choose helpers. In a folder with a label
  they need none.
- A helper reads what it needs from the folder, and that goes to its provider too.

## When it changed

- 2026-10-03: `[servers.NAME]` holds a provider's address and key for its models.
- 2026-10-09: models have labels, a sub-agent can ask a named model, and a task's model
  may hand work to the models chosen for that task (`delegate`).
- 2026-10-27: the helpers ticked for one task are ticked again for the next on that host.
