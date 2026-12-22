# ADR 0051: Task memory: turn cards and notes, searched by words

- Status: **accepted**, as it stands on 2026-12-22; search by meaning and summaries
  written by a model are not built
- Date: 2026-10-15
- The full text, with its amendments: `git show 5c98baef:docs/adr/0051-task-memory.md`

## Rule

1. **Memory has levels, each made the cheapest way.** The events are the log itself. A
   card for each turn says what was asked, how it ended, what it cost, the files
   written, the commands run and the start of the answer; Go makes it from the events,
   so it costs nothing. An episode is the note a compaction already wrote.
2. **What Go derives is not recorded in the log.** Cards can always be made again from
   it.
3. **It is kept beside each log, as `<id>.mem`:** the cards, the notes and the words of
   the events, up to the end of the last whole turn. A read checks the line it ends at
   against the log and folds in only what the log gained. One that does not match is
   made again, deleting it is always safe, and it goes with its task.
4. **There is no database library.** Files nodwyn owns and BM25 cover thousands of
   entries, and nothing is only in `.mem` (ADR 39).
5. **There is one search, not two.** The model has ADR 50's `index-search` and `recall`,
   under ADR 50's switch for earlier tasks. Events found are grouped under the turn that
   holds each, headed by its card. `recall` of a turn's first message adds the card and
   the events of that turn.
6. **A person searches their own logs whatever the switch says**, with `nodwyn memory
   search` and `nodwyn memory recall`, or from the console, a paired phone and a
   read-only console included, since those already read the logs. The console sends a
   task's id, never a folder: the project comes from that task's log, which nodwyn
   wrote. The search asks no model, and says when some logs could not be read.
7. **A match opens as history.** It is a separate view of the events around it, and
   nothing in it, an old question or approval included, reaches the live task.

## Why

A task that runs every day keeps every run in one log (ADR 49), and each run starts from
a handover note, so what an earlier run found was otherwise lost to it. Ranked events
alone do not say what a turn came to; its card does, in a line.

The words are on disk because holding them in memory cost each process 87 MB and 3.6
seconds. On the same 78 logs the files took 1.3 seconds to write, once, and are 10.2 MB;
a later search takes about 20 ms in any process and leaves about 1 MB behind.

Reading earlier tasks gives the model what they said, ran and were shown, words the
person typed included. Results are redacted again and come back as tool output, so an
instruction planted in an old result has the standing of any file the model reads.

## Tried and dropped

- **`memory-search` and `memory-read`, tools of their own:** built the same day as ADR
  50's, they made two ways to search earlier tasks, and 1,528 bytes more in every
  request.
- **Ranking the cards:** the events are ranked instead, tool output included. A long
  review that named a word many times had ranked above the short turn about it.
- **An exact scan of the logs:** it was for what no card kept, which the events' words
  now cover.
- **A task's title among its cards' words:** every turn of a task whose title matched
  ranked alike.

## Known limits

- A `.mem` is written whole after each turn a search folds in. For a scheduled task's log
  of gigabytes that would be hundreds of megabytes a run; appending is the step to take
  if it matters.
- **Decided and not built:** a small embeddings model shipped in nodwyn, to be added only
  if words with vectors beat words alone on about fifty questions the person approves;
  embeddings from a provider; summaries written by the task's model; a panel listing a
  task's cards; and a scheduled run's handover as an episode.
