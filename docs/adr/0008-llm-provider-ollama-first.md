# ADR 0008: LLM client is a Provider interface, Ollama first

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0008-llm-provider-ollama-first.md`

## Rule

**Everything above `internal/llm` sees one interface**, `llm.Provider`, and one request
of nodwyn's own. An adapter turns it into what a server reads, so the recorded request,
its hash and its replay (ADR 9) do not depend on the server.

| `provider` | `dialect` | Asked at | For |
|---|---|---|---|
| `ollama` | none | `/api/chat` | A local model |
| `openai` | none, or `compatible` | `/chat/completions` | Most servers |
| `openai` | `cerebras` | `/chat/completions` | Cerebras: thinking goes back as `reasoning`, not `reasoning_content` |
| `openai` | `responses` | `/responses` | OpenAI's reasoning models, and a ChatGPT plan |
| `anthropic` | none | `/messages` | Claude on Anthropic's own API |

**The person says which one**, in `config.toml` or in Settings. Nothing is inferred from
an address or a model's name, since either may be a proxy or a deployment of their own.
There is no built-in model. A model on a named server takes that server's dialect.

**What a server refuses is reported, not worked round.** No request is sent again with
fields removed, and nothing a person set is dropped: a `seed` goes to the Responses API,
which has none. A refusal comes with advice when nodwyn knows its cause.

**Efforts** are the words a model's entry declares or its provider publishes (ADR 41),
passed on as they are. A model with none is sent none.

**A key goes where its provider reads it**: `x-api-key` for Anthropic, a bearer header
for the others. The key's binding must allow that exact position, so a key bound as a
bearer token is not released to Anthropic.

**The Responses dialect** sends the whole conversation each time with `store: false`, so
the server keeps nothing to continue from. The system prompt goes as `instructions`. The
request asks for a stream, and the reply is read as one unless it opens as a JSON object,
whatever its `Content-Type` says. The last event's output is the reply; if that is
empty, the items the stream finished are.

**Anthropic** requires a reply cap (16,384 when the request names none). An effort is
sent with adaptive thinking, its summary asked for. A prompt's size is what the API
calls `input_tokens` plus what was read from and written to the cache.

**A call cut off at the output limit is dropped**, with a note, when its arguments are
not a whole JSON object. The reply is then asked for again. In a reply that was not cut,
bad arguments reach the tool, which reports them.

Ollama and the Responses API stream. Chat completions and Anthropic are asked for whole
replies (ADR 25).

## Why

- Ollama's own API keeps thinking apart, gives a call's arguments as objects, and takes
  the context's size. Its copy of OpenAI's was passed over for that.
- A server that copies chat completions does not say which extensions it reads: Cerebras
  returned `reasoning` and refused the next request for carrying `reasoning_content`.
- OpenAI refuses an effort beside tools on `/chat/completions` for some models, and every
  turn offers tools. On that API they would take no effort at all.
- Anthropic's OpenAI-compatible address has no effort, thinking or cache control.
- A ChatGPT plan's server refused a system message, labelled its stream as something
  else, and ended it with an empty output. Each failed a real session on 2026-10-07.
- A half-written call sent back in the history made llama.cpp answer every later request
  with a 500, which ended a benchmark task at its fifth minute.

## Tried and dropped

- **Asking for a reasoning summary on the Responses API**: OpenAI may refuse one to an
  organisation it has not verified, and a request that asks for nothing cannot be
  refused for it.
- **A general registry of what models can do**, and free-form provider options: put off
  until a concrete incompatibility needs them.

## Known limits

- The adapters were written from documentation and logs, and are tested against strict
  fakes, since no test uses a real key. What a server really takes shows on the first
  request to it: Settings › Models › Test sends one.
- Claude models before 4.6 refuse adaptive thinking, so an effort offered for Opus 4.5
  is refused. The token budget they take instead is not built.
- Streaming is not built for chat completions and Anthropic, so a long reply there shows
  nothing until it is whole.
- An hour's cache write on Anthropic is estimated at the price of a five-minute one,
  which is lower.

## When it changed

- 2026-10-04: dialects, for Cerebras.
- 2026-10-05: the `responses` dialect, and Anthropic as a kind of provider.
- 2026-10-07: a ChatGPT plan's requests and replies.
- 2026-12-19: a call cut off at the output limit is dropped.
