# ADR 0050: Retrieval: a project index the model searches, recall of the conversation, and earlier tasks when allowed

- Status: **accepted**, as it stands on 2026-12-22; built but for embeddings (§10)
- Date: 2026-10-15
- The full text, with its amendments: `git show 5c98baef:docs/adr/0050-retrieval.md`

## Rule

The parts keep the numbers other files cite. Parts 2, 3, 5 and 7 are about the
repository, 8 about the conversation.

### 1. Three primitives

`index-search` ranks by words in a scope that is always named: `"repo"`,
`"conversation"` or `"earlier"`. `index-update` brings the repository's index up to
date. `recall` returns one event of the log by its seq. None of them asks. They are
tools in a session a person answers; the lean tools (ADR 32) do not include them.

`index-grep` stays, for an exact string or a pattern. `index-search` is for what the
model can describe but not spell.

### 2. What the repository index covers

The files git lists, tracked or untracked and not ignored, and of `.nodwyn/` only the
tracked ones. Without git, the walk `index-grep` does. `index-update` with a path adds
an ignored directory whole. A named document is searched. A directory includes
documents only when asked, under that path, for that call (ADR 70). A change of
document mode invalidates the cached line ranges, since reading a scan can add lines.
A stranger's `.gitignore` can only narrow the index: it can
hide a file from the search, never expose one the guard refuses.

A tree holds at most 20,000 files and 128 MiB of text; a search past that says the index
is partial.

### 3. Every file enters through the guard, and the index holds words, not text

Each file is read by applying `fs-read`, so the folder pin, the denylist and the
project's own checkers apply, and each read is logged. A read the guard would ask about
is refused without asking, so a build never prompts once per file. The text is redacted
before it is cut up, and only line numbers and word counts are stored. What a search
shows is read from the file again, through the whole guard.

### 4. Where the index lives

In nodwyn's data directory, under the project's key, which the model's file tools
cannot reach and a clone cannot write. A file's words are stored once under the hash of
its redacted text, so worktrees and branches share them; each working tree has a
manifest. All of it is derived from the files, and deleting it loses nothing.

### 5. The search keeps it fresh

A search first reads the files whose size, time or inode changed, for at most 10
seconds, and says how many it did not reach. `index-update` reads for up to 60 seconds
a call and goes on at the next. Nothing indexes in the background, so every read counts
against a turn. A search that read a file also removes chunks no tree has named for
seven days, at most once an hour: sessions that only search never call `index-update`.

### 6. Chunks and ranking

A chunk starts at a line that begins a declaration or a heading, by one list of
prefixes for every language, and has 20 to 80 lines. There is no parser. Names are split
as code writes them (`ScrubEnv` is also `scrub` and `env`), and ranking is BM25 with
the path and the first line counted three times. A word over 64 bytes is dropped: a
base64 line made the index as large as the text, for a word nobody searches for.

### 7. What a search returns

Each result is a file, its lines and the three lines that hold the most of the words. A
refusal while reading a result is the answer, and drops the file from the index.

### 8. The conversation

The search ranks what a model could have seen: messages, attachments, plans, summaries,
replies and tool results, sub-agents' included. Searches and recalls are left out, since
a search would find itself. The words are kept beside the log and results are shown
under their turns (ADR 51). Results are tainted `external:log`.

### 9. Earlier tasks, when the person allows it

Off unless the project's entry in `workspaces.toml` has `earlier_tasks = true`. The
console writes it, on this computer or from a device with the person's passkey after a
touch; no repository, model or linked nodwyn can. It is read at every call, for `recall`
too, and an answer of "off" says where to turn it on. It covers the project's other
tasks, its worktrees' and archived ones included. The switch is about what the model
reads: a person searches their own logs whatever it says.

### 10. Embeddings: designed, not built

They wait until a model is configured for them (the person's answer 1). They would then
be a second list fused with the words', and choosing the model would be consent to send
it the redacted text.

## Why

The 78 logs of 2026-09-30 to 2026-10-09 held 1,614 searches by regular expression, and
57% of them were lists of three or more guessed names: a concept looked for by what it
might be called. Replayed as plain words, ranking put the file the model went on to read
in the top five for 81% of those followed by a read.

Embeddings found no more. For 46 requests that led to edits, an edited file was in the
top five for 27 with words, 25 with a small local model's vectors and 28 with both. The
requests name code, which favours words; a larger or hosted model was not tried.

The need to read the conversation back was modest in those logs (129 calls repeated one
whose result had been elided). It and earlier tasks were built because the person asked.

nodwyn's 712 files took 1.3 seconds to index, into 6.5 MB, and a search about 90 ms.

## Tried and dropped

- **`index-symbols`, an outline by Tree-sitter:** no model called it in 85 sessions, and
  it carried 1.1 MB of grammars. The outline built later went the same way (ADR 32).
- **The conversation's and earlier tasks' words in memory:** 87 MB and 3.6 seconds for
  each process. They are on disk now (ADR 51).
- **Checking every file's path at each search:** resolving links cost 0.5 seconds for
  5,000 files. A session checks a file once for each state it finds it in.

## Known limits

- A folder mounted in the workspace is not indexed.
- A secret of unknown shape enters the index's words, as it would enter the log.
- Any changed file rebuilds the index in memory from every chunk, and two sessions on one
  tree do not share it.
- The measure this was to be judged by (§13 of the full text: whether the lists of
  guessed names go down, or else the search goes) has no result recorded here.
