# ADR 0040: A conversation's model is a choice

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-03
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0040-a-conversations-model-is-a-choice.md`

## Rule

- **A conversation talks to one chosen model**: the default (`[control]`), a
  `[models.NAME]` entry, or a model on a configured `[servers.NAME]`, which needs no
  entry of its own. `(model-turn)` asks that model, and `(model-turn "NAME")` still
  asks another for one turn. The choice includes an effort
  ([ADR 41](0041-model-providers-and-efforts.md)).
- **The choice is in the conversation's log**, as `session.model`, with who made it
  and the window's settings from then on. Resuming restores it.
- **nodwyn never replaces the choice with another model.** If `config.toml` no longer
  offers it, the conversation opens, says what it was left on, and asks nothing until
  a person chooses.
- **A choice made while a turn runs waits for the turn to end**, and applies before
  another can start. If it cannot apply, the conversation keeps its model and says
  why. An attachment in progress and an active run refuse the change.
- **The window is sized for the new model**, as if the conversation had been opened on
  it. The change is refused when the conversation cannot fit the model's context less
  its reply cap: the person is told to compact first. If nobody knows the model's
  context, nothing is judged. Changing only the effort sizes nothing again.
- **A choice carries no key, address or binding.** A model on another server is
  reached with that server's key, and every request checks its binding. A model whose
  key is in a keychain this task does not have is refused.
- **Whether a model takes images is asked again after a change**, since one server can
  offer both kinds. An image goes only to the host it was confirmed for
  ([ADR 22](0022-cowork-workspaces-attachments-mcp.md)).
- **This computer chooses, and so does a device signed in with the person's passkey.**
  A device paired by a plain invitation opens tasks on the default model and cannot
  move them ([ADR 30](0030-one-app-three-ways-to-reach-it.md)).
- In a labelled folder only a model with the folder's labels can be chosen
  ([ADR 71](0071-a-folder-and-its-models-carry-a-label.md)).

## Why

- A server already offered hundreds of models under one key, but a conversation could
  use only the one in `[control]`, and changing that affected only the next session.
- The log lives in nodwyn's data directory and never in a repository, so a stranger's
  clone cannot point a conversation at another model. A restored choice is checked
  against `config.toml` again, so it can reach nothing the person has not set up.
- Falling back to the default would send a conversation to a provider nobody chose for
  it.
- The running turn has already asked its model, and an attachment was confirmed for
  the model it named, so neither can change underneath.
- User messages are never trimmed, so a conversation can outgrow any window.
- Which model answers decides where the conversation's content goes. A device that only
  answers questions does not decide that.

## Tried and dropped

- **Refusing a choice while a turn runs**, and **falling back to `[control]`** for a
  model that is gone (both until 2026-10-04).
- **The full-screen terminal client's `:model` command** went with that client.

## Known limits

- Only one choice is queued: a later one replaces it.
- In line mode a model is chosen only as the task opens or resumes (`--model NAME`).
  `nodwyn run` has no way to choose one.
- The console's picker lists named models only, not every model a server offers.
