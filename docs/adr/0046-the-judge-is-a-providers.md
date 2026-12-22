# ADR 0046: The judge is a provider's

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-06
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0046-the-judge-is-a-providers.md`

## Rule

1. **`[judge] server` names a provider**, a `[servers.NAME]` of kind `jev` or
   `openai`, and is the judge new tasks start with. Its questions go to that server's
   address with its key, where the key is bound. With no server named there is no
   judge. A server of another kind, or one with no key named, is refused when the
   file loads. The table is read only from the person's own `config.toml`, so a
   repository cannot send questions anywhere.
2. **An old `[jev]` table is refused, not read.** The message says what replaces it.
3. **Jev is a kind of provider that has no chat models.** Its key is stored and
   listed like the others, and is bound for `POST` alone.
4. **The request follows the provider; the answer does not.** Jev has its own API and
   OpenAI its Decisions API. Both answers become the same Scheme values, and
   redaction, the binding check and the log cover both. A judge that declines is an
   error to whoever asked.
5. **There is one set of primitives**: `judge-yes-no`, `judge-score` and
   `judge-choice`. None takes a key or a handle (ADR 20). `judge-available?` says
   whether the task has a judge whose key is stored.
6. **An `openai` judge is OpenAI's own server, at `api.openai.com`.** Other servers
   that speak OpenAI's chat API have no Decisions API, so every question would fail.
   The exception is a server `[judge]` itself names, which is the person's own word.
7. **nodwyn knows each judge's price**, kept apart from the chat price of the same
   model: $0.042 per million input tokens for Jev, $0.10 for `gpt-6-luna`, and
   nothing for output. A judge's spend counts in the task's.

**The judge answers nothing for the person, and no loop asks it.** It is a tool: a
strategy written in Scheme may ask it, and so may the model at
`judge.content = "full"`. A command, a write or a new host is never put to it.

## Why

A provider already had an address, a bound key and a place in Settings, and a person
with an OpenAI API key already holds the key its Decisions API takes.

The judge left the loop because it was not helping there. The commands it answered now
run in the work box without a question (ADR 65). The plans it scored are no longer
drafted (ADR 32). And it cost a request before every message. It stays because a
strategy can use an answer that comes with a probability.

## Tried and dropped

- **The judge answering commands and new hosts** (`approval.commands`,
  `approval.network`, `nodwyn run --judge`, `judge.approve_threshold`), and **the
  judge deciding whether a plan is needed and scoring it.** Both went on 2026-12-19.
  The old settings still load, and nothing reads them.
- **A chat model as the judge.** Its probabilities would come from token
  probabilities, which Anthropic does not give, or from a number the model states.
  Neither is calibrated as these services' answers are.

## Known limits

- OpenAI's Decisions API has not been called by nodwyn's tests, which use a fake
  written from its guide. What a question used is counted when the answer reports it.
- The two judges may give different probabilities for the same question, and nothing
  here has compared them. A threshold in a strategy is for the judge it was set on.

## When it changed

- 2026-10-08: a task may choose its own judge, and a ChatGPT plan's sign-in is no
  judge (ADR 47).
- 2026-12-19: the judge left the loop. It answers no question of the person's, a
  run takes no `--judge`, and the default loop asks it nothing.
