# ADR 0041: Providers, models and efforts are chosen in the console

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-04
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0041-model-providers-and-efforts.md`

## Rule

**Efforts**

- An effort is a word the provider takes, passed on as it is. A model takes the efforts
  its entry lists, else those its provider publishes. One with neither is offered none
  and sent none. An effort the model does not take is refused, never dropped.

**Providers and keys**

- A provider is a `[servers.NAME]`, known by its name, so two may share an address.
  Its kind (Ollama, OpenAI-compatible or Anthropic) and its dialect are chosen by a
  person, never guessed from the address.
- Only `settings.provider.write` saves a provider or a key. The key goes to the
  keychain, bound to that host alone for `POST` and `GET`, and is replaced in place.
  It follows a change of path or port, never a change of host. It needs https unless
  the server is on this computer or remote HTTP was allowed.
- A provider's model list is asked with its key, through the same binding check as
  any request. The readiness check asks without a key and only learns whether the
  server answers.
- Readiness names what to fix, the key's state first. **Test** sends one short request
  with nothing of any task in it.

**A model's settings**

- They are its `[models.NAME]` entry's. `[control]` keeps which model is the default
  and its effort, and takes the rest from the first entry for the same model on the
  same server. An entry borrows nothing from another entry.
- `settings.control.write` only chooses the default. It takes no address and no key.
- What an entry leaves unset is filled by what the provider publishes, from a snapshot
  of models.dev built into nodwyn, found by the server's host and the exact model id.
  The table of hosts is in nodwyn's source.
- A context nobody gives (entry, catalogue or the server's list) is the smallest that
  the catalogue's providers publish for a model of that name. Prices and efforts are
  never taken by name. Failing that, the window keeps its default size and the console
  says so.
- The reply cap comes out of the context. It is the entry's, else the published one but
  at most a quarter of the context, else `window.output_reserve`. The window grows and
  shrinks to fit what is left.
- Each price is the entry's own when set, else the published one. Published cache-write
  prices and long-prompt tiers apply only while the entry sets no price.

**Choosing**

- New task and a conversation share one picker. A conversation is matched to the list
  by the model it talks to and its server, not by the entry's name. A choice that
  cannot be had is shown with the reason, never replaced
  ([ADR 40](0040-a-conversations-model-is-a-choice.md)).
- A new task starts on what was chosen last: the host and, for each host, the model
  and effort, judge, helpers and use of a worktree. This computer's daemon keeps these
  in `new-task.toml`. The choice never changes the default.
- The first run uses the same forms as Settings.
- A device paired by a plain invitation changes none of this. A linked nodwyn may
  change models and the default, never providers or their keys
  ([ADR 54](0054-several-hosts-in-one-window.md)).

**When a request fails**

- A refusal that would come again (400, 401, 402, 403, 404, 422, or a request over the
  model's context) is not sent again unchanged. The exception is a 404 that a relay sends
  for a provider that failed: OpenRouter's "Provider returned error". That, a 429, a 5xx
  or a lost connection is sent again up to four times, starting two seconds apart and
  doubling. A server's `Retry-After` is honoured up to five minutes.

## Why

- A provider that refuses a field it does not know, as OpenAI refuses an effort for a
  model that does not reason, makes guessing unsafe.
- OpenAI's and Cerebras' APIs state neither a context length nor a price, and list
  models only to a key. Without the catalogue, 1M-token models ran in the default
  window of 61,440 tokens and compacted twice in 48 seconds.
- The catalogue describes models and never supplies an address, so it cannot decide
  where a request goes. Nothing in the build, the tests or a running nodwyn asks
  models.dev; `go generate ./internal/catalogue` does.
- Settings held in `[control]` went stale beside the model's entry and were lost when
  another default was chosen. Each field of `config.Model` now carries a `scope`, and a
  test fails for a field without one.
- A second way to save a key, in `settings.control.write`, left the old key stored and
  bound after a new one was given.
- The choices for the next task are the daemon's because a browser's storage belongs to
  one address in one browser. The file names choices and never a policy: each is
  checked again when a task opens, and neither a model nor a repository can write it.
- On 2026-10-17 one relayed 404, among thousands of good requests to the same model,
  ended an unattended session.

## Tried and dropped

- **Asking for the model list without a key**: refused by OpenAI and Cerebras.
- **Matching a conversation to a choice by its name**: a model that became the default
  looked as if it had been removed.
- **A first-run page with its own form**: it knew none of what Settings knew.
- **Two retries, at two and four seconds**: too short for a rate limit counted over a
  minute. Four since 2026-12-19.
- **The full-screen terminal client's `:model`** went with that client.

## Known limits

- The catalogue changes only with a new nodwyn. Refreshing it while running is not
  built.
- `[control]` can still restate a model that has an entry. Making it only a name would
  need existing files migrated.
- Only OpenRouter's envelope for a relayed failure is recognised, and Test still
  reports one as "no such model".
- Claude through Bedrock or Vertex is not built: they sign requests differently.

## When it changed

- 2026-10-05: a model's settings are its entry's; its list is asked with its key; the
  reply cap comes out of the context; the catalogue fills what an entry leaves unset,
  and sizes an unknown model by its name; a price set alone is kept; the images choice
  shows what applies; Anthropic and Baseten can be chosen.
- 2026-10-06: servers are known by name, and the first run uses Settings' forms.
- 2026-10-08: the terminal client's `:model`, and one card for each provider.
- 2026-10-17: a relay's report that its provider failed is retried.
- 2026-10-27: a new task starts on the choices made last.
