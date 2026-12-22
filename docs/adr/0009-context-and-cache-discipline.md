# ADR 0009: Context and cache discipline

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0009-context-and-cache-discipline.md`

A provider reads a prompt again cheaply, or at once, when it starts as the one before
it did. This record is about keeping that start unchanged.

## Rule

**A request only adds to the one before it.** The system prompt and the list of tools
are fixed once `init.scm` has run, and nothing may change them during a session. The
person's request, and a plan, are messages where they arrive. The window changes what it
has already sent only by trimming, folding a result or compacting (ADR 32).

**Trimming is rare and permanent.** Above its high water mark the window is cut to its
low one, the oldest first: attachments, then tool results, then replies. What a person
or the loop said is never cut. What was cut stays cut. A reply goes together with the
results of its calls, and the last four entries stay. The marks are 60Ki and 30Ki tokens
for a small context. For a larger one they are three quarters of the context less the
reply's room, and half of that, unless `config.toml` sets them.

**A long result is shown by its ends.** The cut is at line ends and names the lines left
out, so that they can be asked for. The limit is 3,072 tokens, growing with the window to
a 48th of the high mark and at most 16,384. A file that is read gets twice that.

**A fold has to pay for itself.** Old reads are folded when that takes out at least half
of what the server must then read again, when the cache is not serving the conversation,
or when the context is three quarters full.

**A reply's reasoning goes back with it**, in the form its provider reads:

| Provider | What goes back |
|---|---|
| Ollama, chat completions | Its text, as the log redacted it |
| Chat completions with `reasoning_details` (OpenRouter) | Those details whole and unread, in place of the text |
| Anthropic | Its signed blocks, each where it came among the calls |
| Responses | Nothing, unless the model's entry sets `keep_reasoning` |

Encrypted or signed reasoning is left out after something earlier in the window was cut
or folded, since the provider checks what came before it. `reasoning_details` and kept
Responses reasoning go back only to the server and model they came from. Details the
log's redaction would change are not kept. No client shows any of it.

**The provider is told what it needs to cache.**
- A chat-completions or Responses request names its session, by a digest that says
  nothing else, in `prompt_cache_key`, `X-Session-Id` and `X-Session-Affinity`. A ChatGPT
  plan's request also has the three headers Codex sends. `cache_key` narrows this to the
  headers, or turns it off.
- Claude caches only when asked. A model on Anthropic's own API asks unless its entry
  says `cache_control = "none"`. Elsewhere the person sets it, since nothing is inferred
  from a model's name.

**Every request can be rebuilt from the log.** The log keeps the window's recipe, a
version and its sizes, and a hash of each request. `nodwyn replay SESSION --window SEQ`
builds the request again and prints it only if the hash matches. A change to how windows
are built is a new version, and the old ones stay in the code. An image is in the hash by
its digest. A resumed session needs only the events from where its window starts.

**A request the server refuses as too long** is trimmed to three quarters of what was sent
and sent once more. A failed request is tried again four times, after 2 to 16 seconds or
longer if the server says so, up to five minutes.

## Why

- On the first local server, a window kept exactly at its limit was read again in full at
  each request, 40 to 48 seconds for 85,000 tokens.
- With the request in the system prompt, a person's second message read none of its
  120,906 tokens from the cache and cost about four times the request after it.
- Servers keep a cache on each replica. One OpenRouter session read 8.3% of its prompt
  from it before requests named their session. A ChatGPT plan read 1% to 6%, and 84%
  with Codex's headers.
- A Claude session of 807,710 prompt tokens read none from the cache, for want of asking.
- Without its signed reasoning, Claude worked out one fix 14 times, at about 19,000 tokens
  each, in a turn that cost $9.29.
- At a fixed limit of 3,072 tokens, 13% of 3,701 reads lost their middle, and a quarter of
  those were read again. On a benchmark, 31 of 60 cut reads were.
- Results left without their calls were refused by Cerebras.
- The log can hold encrypted reasoning because redaction replaces known shapes of key,
  never a string for looking random: it changed none of 9,000 random blobs.

## Tried and dropped

- **Keeping a model's reasoning out of the window**, to save room in a small context. A
  model then began each request from the tool results alone.
- **`keep_reasoning` for gpt-6.1-sol.** Three runs each way on one task, in mixed order,
  each from a fresh copy of the repository and graded by a hidden test. With it: fewer
  replies (42 against 47), as many calls, more reasoning a reply (301 tokens against
  199), and no time or output saved. It stays off by default, for a later model to be
  measured the same way.
- **Summaries of a finished span, written by a person** (`nodwyn summary`). Never used
  outside its tests. A log that has them still replays.

## Known limits

- The hash shows that a request was rebuilt correctly. It is not a seal against tampering.
- The window counts a token for three bytes, which is an estimate.
- The rule on which signed blocks go stale follows Anthropic's documentation, not a run
  against its API. Whether `reasoning_details` help was not measured.
- A breakpoint of its own for Claude's system prompt, which would survive a fold, is not
  built.

## When it changed

- 2026-10-02: requests name their session, and thinking goes back on its reply.
- 2026-10-04: the request and its plan are messages, the field for thinking follows the
  server's dialect, and a trim keeps calls and results together.
- 2026-10-05: Claude is asked to cache; its signed blocks go back; the limit on a result
  grows with the window, and a cut names its lines.
- 2026-10-07: Codex's session headers for a ChatGPT plan, `keep_reasoning`, and the cache
  rate of a whole session in the console.
- 2026-10-15: `reasoning_details` go back, and a window is built from where it starts.
- 2026-10-16: a file that is read is shown up to twice the limit.
- 2026-12-19: Anthropic caches by default, a request too long is trimmed and sent again,
  four retries, and no new hand-written summaries.
