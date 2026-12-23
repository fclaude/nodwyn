# ADR 0047: A task's judge is a choice, and Settings sets judges up

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-08
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0047-a-tasks-judge-is-a-choice.md`

What the judge is, and what it is for, is ADR 46.

## Rule

1. **Each task has its own judge, or none.** It is `[judge]`'s unless the task was
   opened with another or moved to one. It can be changed only between turns, since a
   judge chosen halfway would judge half of a turn. The choice is checked, then logged
   as `session.judge` with who made it, then applied; a refused choice changes
   nothing. A resumed task keeps its judge. If that judge is no longer in
   `config.toml`, the task has none and a note says so. It is not given `[judge]`'s,
   which would send its text somewhere nobody chose for it.
2. **The primitives ask for the task's judge on every call.** They exist whenever a
   keychain is open and `judge.content` is not `none`, even with no judge set up,
   because the list of primitives is fixed when a task opens (ADR 9) and its judge is
   not. Moving to another judge also moves the host and key the guard checks, so the
   guard never approves one destination while the text goes to another. The model's
   own judge tools are different: it has them only if the task started with a judge
   that could be asked, at `judge.content = "full"`.
3. **A ChatGPT plan's sign-in is no judge.** The keychain sends a plan's token only to
   the plan's chat addresses, so every question would fail. It is refused when chosen,
   with a sentence saying that an API key is needed.
4. **Nobody types the judge's model.** Each provider has one (`jev-latest`,
   `gpt-6-luna`). A `[judge] model` or price written by hand applies only to the server
   `[judge]` names, so a task on another judge is not asked or priced as that one.
5. **Settings has five tabs, one of them for the judge**: General, Models, Judge, Keys
   & devices, This browser.
   - *Saving has one rule.* A setting waits in the bar at the foot of the page and is
     saved with the others. A key, a passphrase, a provider or a model acts at once,
     since a secret is never kept waiting; so does what concerns only this browser.
   - *Each thing has one place.* The default judge is chosen under Judge and nowhere
     else, and turned off by choosing No judge. A key's value is replaced under
     Credentials. A judge is set up with its key alone.
6. **The judge is one of a task's rare choices**: under **Options** in New task, and in a
   conversation's model picker, whose line names a judge only when the task has one. The
   select is always in its place when the folder has no label. With no judge to choose, or
   where this window may not choose, it says so and is disabled. A judge that cannot be
   asked does not stop a task: the Scheme that asks it gets an error, and the picker says
   so in New task without Options being opened.
7. **A device that only answers chooses no judge**, since the judge is shown a task's
   text and where that goes is the person's to say. A device signed in with the
   person's passkey may choose, as this computer does (ADR 30).

A task in a labelled folder has no judge, because a judge carries no label (ADR 71).

## Why

Each fault was in the logs of real sessions. Settings offered a ChatGPT plan's server
as a judge, and all three questions to it on 2026-10-07 failed. The model was a text
field, someone typed `Jev` into it, and the service answered `400 Bad Request`. With
the model wrong there was no known price either, so they typed the price as well.

Settings had grown to seven tabs, three ways of saving and two places for the default
judge, and a person could not tell what a click had saved.

## Tried and dropped

- **Registering the primitives only when a judge was already set up.** Someone who
  added a judge while a task was open had to close and resume it.
- **Applying the new settings before checking the choice.** A refused request then
  changed the task's judge with no record of it.
- **Hiding the select when there was little to choose.** The same page had it on one
  host and not on another, with nothing to say why.
- **The select beside the model in New task.** Most tasks have no judge, and every
  composer opened with a second field that read "None set up".
- **Tabs for Context and for Documents & containers.** Each held one section that is
  seldom used. They are under General, in a fold called Advanced.

## Known limits

- A task opened with no keychain, or with `judge.content = "none"`, must be closed and
  resumed before it can have a judge.
- A judge chosen while a turn runs is refused, not queued as a model is.
- Line mode and `nodwyn run` ask `[judge]`'s judge and have no way to name another.

## When it changed

- 2026-10-17: a device signed in with the person's passkey may choose a task's judge.
- 2026-10-28: a task opened before any judge was set up can be given one, from the
  settings as they are when it is chosen.
