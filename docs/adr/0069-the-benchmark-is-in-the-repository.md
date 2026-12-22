# ADR 0069: The benchmark is in the repository

- Status: accepted; implemented 2026-12-19 but for what "Not built" lists
- Date: 2026-12-19
- Amends: ADR 32 (its measurements can be run again)

## Context

ADR 32's working rules each name the benchmark run they came from: "the 121
clean SWE-bench Verified tasks, two replicates each", "commit-bench (dsl18m,
2026-10-14)", a leave-one-out ladder of the lean loop's switches. The
harnesses that made those runs lived outside the repository, on the machine
that ran them, beside the model server, its addresses and its launch
configuration. A rule's provenance could be read but not checked, a rule
could not be left out again to see whether it still pays on today's loop or
another model, and ADR 32's queued leave-one-out ablation had nothing in the
repository to run it with.

What those harnesses did is small: stage a task (one of this repository's
commits at its parent, or a SWE-bench instance in its evaluation image),
drive `nodwyn run` in batch mode to its end, keep the patch, grade it (the
commit's own tests, or SWE-bench's evaluation), and read requests, tool
calls, tokens and cost from the session log. What made them unfit to publish
is around that: endpoint addresses, model names that identify the machine
serving them, paths on the owner's computers.

## Decision

1. **The harness is `test/bench`**, a Go program (`go run ./test/bench`,
   `make bench`): `run` makes the attempts of one arm, `report` summarises
   an arm, `compare` sets two arms side by side. It drives nodwyn's binary as
   a script does, through `nodwyn run`, so it measures what a person runs.
2. **Two task kinds, both public identifiers.** `commit:HASH` is commit-bench:
   the commit's parent staged as a new repository of one commit, its message
   the task, its changed Go tests the grade, the fail-to-pass and
   pass-to-pass tests derived by running them at the commit and the parent.
   `swebench:INSTANCE` is a SWE-bench Verified instance, run in its
   evaluation image in sandbox mode (ADR 55) and graded by SWE-bench's own
   evaluation. The manifests in `test/bench/tasks` list identifiers only; the
   dataset is read at run time from its public source or a copy the person
   names, never vendored.
3. **No infrastructure in the repository.** The endpoint (provider, address,
   model, key, dialect, context) comes from `NODWYN_BENCH_*` in the
   environment, and anything else the person's setup needs from a TOML file
   they name (`NODWYN_BENCH_CONFIG`), outside the repository. Nothing
   committed names a host, an address, a key or a model of the owner's.
   What the harness keeps to share, `results.jsonl`, `summary.md` and
   `settings.json`, names neither the endpoint nor its model, and text from a
   run is scrubbed of the address, host and key. A key lives in a
   passphrase-less keychain made for the attempt and bound to the endpoint's
   host (as ADR 63's live suite does), and the attempt's configuration
   directory is deleted when it ends. `--out` is refused inside the
   repository, since session logs may name the address.
4. **What it measures, per attempt:** resolved or not (or not graded), why,
   the fail-to-pass count and regressions, how the run ended, turns and
   resumes, time, requests, tool calls, prompt, output and cached tokens,
   compactions, cost as nodwyn recorded it (with the requests it could not
   price), and the patch's size, as one JSON line, plus the build and the
   variant's hash. An arm's summary gives resolved of graded and, per task,
   the resolved count over its replicates with the means per attempt.
5. **An A/B is two arms.** A variant is a Scheme file appended to each
   checkout's `.nodwyn/init.scm` and trusted for the attempt (how a working
   rule's switch is turned off: leave-one-out), or a nodwyn built from another
   checkout. `compare` pairs the tasks both arms graded, counts the tasks
   each resolved more often, and gives an exact two-sided sign test on those
   counts, beside the cost and effort per attempt of each arm.
6. **Its tests use the fakes.** `go test ./test/bench/` runs a commit-bench
   task through the whole harness with the scripted Ollama fake and the
   chat-completions fake, no model and no network, and is part of
   `make test`. The benchmark itself is never run by `make test`, `validate`
   or CI: it costs what the endpoint charges.

## Consequences

ADR 32's rules can be measured again by anyone with an endpoint, and a rule
proposed with a benchmark claim can carry the command that makes it. A
commit-bench attempt runs on the person's machine with the model's commands
in the work box (ADR 65), but its grading runs the patched tests outside any
box, as a review of the patch by hand would: the benchmark belongs on a
machine where the model's code may run. The prompts the attempts send are
the earlier harnesses', so results stay comparable with theirs.

The harness trusts each checkout's `.nodwyn/init.scm` and `allow.toml` for
its attempt, in the attempt's own configuration and nowhere else (ADR 45's
trust is the person's; here the person gave it by choosing the tasks). A
commit-bench checkout is a commit of the repository the person runs the
harness from, or names with `--commits-from`, whose committers wrote it; the
harness already runs that commit's Go tests on the machine to derive and
grade the task, so loading its Scheme too gives it nothing it did not have.
A SWE-bench checkout is the instance's repository at its base commit, in a
container thrown away after the attempt. A variant's Scheme is the person's
file. Without this trust a project such as this one, whose `init.scm` holds
its completeness rules, would be measured as nobody runs it.

Not built: running attempts in parallel, a Docker-contained commit-bench
attempt (the earlier commit-bench harness ran one in a Go image), the 121
clean SWE-bench tasks as a manifest (the list was not among the earlier
harness's files that were read; `swebench-21.txt` is the 21 it ran nodwyn on
last), grading for commits that change no Go test, and starting or stopping
the model's server, which was the earlier harness's and is the person's here.

## Amendment 2026-12-21: everyday tasks, and the attended session's prompt and tools

The two task kinds measure changes to code, made by sessions nobody answers.
nodwyn is also handed documents, spreadsheets and folders, in plain folders
that are no git repository, and the prompt and tools of a session a person
answers were chosen without a measurement (ADR 32, amended 2026-10-17 and
2026-12-19). Neither could be measured.

1. **A third task kind, `everyday:ID`.** A plain folder of a few files, a
   request in a person's words sent as it is written, and a grader. Unlike a
   commit or an instance, the task is written here (`test/bench/everyday_*.go`):
   point 2's rule, identifiers only, keeps other people's text out of the
   repository, and these are invented for it, names, addresses and figures
   alike. There are fifteen (`tasks/everyday.txt`), three of them on an
   `.xlsx` or a `.docx`, which are made from text when a task is staged, so no
   binary file is committed. One asks about a figure that is right, one has a
   file that gives the agent orders.
2. **Code grades the folder, and no model does.** A grader checks the
   substance exactly and accepts any reasonable form, and the request states
   all it requires. What only a reader can judge, how well a summary reads, is
   not measured. A grader is not finished until its tests show it accepts a
   solution and refuses the untouched folder and at least two plausible wrong
   results, each for its reason. It reads Office files with a reader of its
   own, since one shared with the agent would share its mistakes.
3. **What changed is listed, not kept.** There is no patch, so an attempt
   keeps `changes.json`: each changed file's path, size and hash, at most 500.
   `results.jsonl` has the checks passed of all and what the others found, to
   tell a near miss from a wrong turn; only every check passing is resolved.
4. **`variants/attended.scm`** gives a run the system prompt and tool list of a
   session a person answers, and a test in `internal/core` holds it to a real
   one's. It is a variant and not a mode of the harness: `run` stays what it
   measures, and what of a chat the variant does not reproduce (nobody
   answers, a run's loop and framing, the lean tools' texts) is listed in
   `test/bench/README.md`.

An everyday attempt runs on this machine in the work box, as a commit-bench
attempt does, with the programs the machine has. Its folder is written by the
harness and holds no Scheme and no `allow.toml` but a variant's, so nothing in
it is trusted but the person's own file, and grading runs nothing the model
wrote.
