# The benchmark

`test/bench` runs nodwyn, built from a checkout, on a set of tasks against a
real model, grades each attempt, and writes what it measured (ADR 69). It is
how the working rules of ADR 32 were measured, kept in the repository so a
rule's claim can be measured again, and a rule left out to see what it costs.

**A run costs money.** Every attempt is a whole `nodwyn run` against the
endpoint you name: on a hosted model, tens to hundreds of requests a task,
and a SWE-bench task can take most of the 40-minute wall. Start with one task
and one replicate, cap each attempt's spend with `--cost-cap`, and read the
first summary before a whole set. Nothing in `make test` or `validate` runs
it; its own tests use the fakes in `test/fakes`.

## Tasks

A manifest lists tasks, one a line, `#` starting a comment:

- `commit:HASH`, **commit-bench**: one of this repository's commits replayed.
  The checkout is the commit's parent, as a new repository of one commit (no
  history holds the answer); the task is the commit's message; the grade is
  the Go tests the commit changed. Before the first attempt the harness
  derives the task by running those tests' packages at the commit and at its
  parent with the commit's test files in place: a test that passes at the
  commit and not at the parent must pass (fail-to-pass), one that passes at
  both must not fail (pass-to-pass). The derived task is kept in
  `OUT/tasks/`.
- `swebench:INSTANCE`, a **SWE-bench Verified** instance. The attempt runs in
  the instance's own evaluation image (`swebench/sweb.eval.x86_64.*`), whose
  `/testbed` is the checkout, in sandbox mode (ADR 55), with the image's
  other refs, reflog and unreachable objects removed first; SWE-bench's own
  evaluation grades the patch. The dataset is read at run time from its
  public source and never kept here.

| Manifest | Tasks |
|---|---|
| `tasks/commit-bench-10.txt` | ten commit-bench commits, the short list |
| `tasks/commit-bench.txt` | the 73 commit-bench commits |
| `tasks/swebench-21.txt` | 21 SWE-bench Verified instances, a mixed twelve and a harder nine |

## The endpoint

The harness reads the model from its environment, never from a file in the
repository:

| Variable | What it is |
|---|---|
| `NODWYN_BENCH_PROVIDER` | `ollama`, `openai` (any chat-completions server) or `anthropic` |
| `NODWYN_BENCH_URL` | the endpoint's address, with its version path |
| `NODWYN_BENCH_MODEL` | the model to ask |
| `NODWYN_BENCH_KEY` | its key; unset for a keyless server (Ollama takes none) |
| `NODWYN_BENCH_DIALECT` | optional: a chat-completions dialect, or `responses` |
| `NODWYN_BENCH_NUM_CTX` | optional: the context to ask for, in tokens |
| `NODWYN_BENCH_CONFIG` | optional: a TOML file of yours appended to each attempt's `config.toml` (prices, so cost is known; `[window]`; other `[models.*]`) |
| `NODWYN_BENCH_OUT` | where attempts and results go, if `--out` is not given |

SWE-bench tasks also need:

| Variable | What it is |
|---|---|
| `NODWYN_BENCH_DOCKER_NETWORK` | the Docker network the task's container joins: one that reaches the endpoint and, as the earlier harness had it, nothing else |
| `NODWYN_BENCH_CONTAINER_URL` | optional: the endpoint's address as the container sees it, when that is not `NODWYN_BENCH_URL` (an endpoint on the host's loopback) |
| `NODWYN_BENCH_PYTHON` | a Python with `swebench` installed (`pip install swebench`), for the dataset and the evaluation; default `python3` |
| `NODWYN_BENCH_SWEBENCH_DATASET` | optional: a local copy of SWE-bench Verified as JSONL, read for the task text instead of fetching it |

Each attempt has a nodwyn of its own: its configuration, data and state are
directories in the attempt's (`XDG_*`), so nothing of yours is read, and a
daemon on a socket of its own. A key goes into a keychain made for the
attempt, without a passphrase, bound to the endpoint's host alone, as the
live suite does (ADR 63); the attempt's whole configuration directory, the
keychain with it, is deleted when the attempt ends. What the harness keeps to
share (`results.jsonl`, `summary.md`, `settings.json`) names neither the
endpoint's address, its host, its key nor its model; a run's reason is
scrubbed of them. The session logs it leaves in the attempts' directories may
name the address, which is why `--out` must be outside the repository.

## Running it

```sh
export NODWYN_BENCH_PROVIDER=openai NODWYN_BENCH_URL=https://… NODWYN_BENCH_MODEL=… NODWYN_BENCH_KEY=…
make bench BENCH_FLAGS="--tasks test/bench/tasks/commit-bench-10.txt --out ~/bench --label baseline --cost-cap 2"
```

`make bench` is `go run ./test/bench run $(BENCH_FLAGS)`. The flags:

| Flag | Default | What it does |
|---|---|---|
| `--tasks FILE` | | the manifest |
| `--out DIR` | `$NODWYN_BENCH_OUT` | where everything goes, outside the repository |
| `--label NAME` | `baseline` | the arm: its results go in `OUT/NAME/` |
| `--replicates N` | 1 | attempts per task |
| `--jobs N` | 1 | attempts run at once; each has its own checkout, configuration, data and daemon, so they share only the endpoint (mind its rate limits) |
| `--scheme FILE` | | a variant's Scheme, appended to each checkout's `.nodwyn/init.scm` |
| `--nodwyn-src DIR` | this checkout | where nodwyn is built from |
| `--commits-from DIR` | this checkout | where commit-bench's commits are read |
| `--wall`, `--max-turns` | 40m, 3 | each attempt's `nodwyn run --budget-wall` and `--max-turns` |
| `--resumes N` | 2 | how often a run that stopped for marking no plan step is resumed |
| `--cost-cap USD` | none | each attempt's `nodwyn run --budget-cost` |

A commit-bench attempt runs on this machine: `nodwyn run --unattended
--yolo` in the staged checkout, the model's commands in the work box
(ADR 65). Grading runs the patched tests on this machine outside any box, as
reviewing the patch by hand would; run the benchmark where you would run the
model's code. A SWE-bench attempt runs `nodwyn run --sandbox container` in
its container. A checkout's `.nodwyn/init.scm` (this repository has one) is
trusted for the attempt, in the attempt's own configuration, so a project
runs as its people run it.

Attempts run replicate by replicate, `--jobs` of them at once (one by default); commit-bench tasks are derived first, once each. Each is a line of
`OUT/LABEL/results.jsonl` as soon as it is graded; started again with the same
label, a run skips the attempts the file has, so an interrupted run goes on
where it stopped. At the end `OUT/LABEL/summary.md` is written and printed:
resolved of graded, and per task the resolved count with cost, requests, tool
calls, prompt and output tokens and time per attempt. `go run ./test/bench
report OUT/LABEL/results.jsonl` prints it again.

A line of `results.jsonl`:

| Field | What it is |
|---|---|
| `label`, `task`, `replicate` | which attempt |
| `resolved` | true, false, or null when it could not be graded |
| `grade` | what decided it: `tests`, `empty patch`, `patch does not apply`, `build failed`, `error: …` |
| `f2p`, `f2p_failed`, `regressions` | fail-to-pass tests passing of all, those still failing, pass-to-pass tests that failed |
| `status`, `reason`, `turns`, `resumes` | how the run ended (`nodwyn run status`) |
| `seconds`, `requests`, `tool_calls`, `prompt_tokens`, `output_tokens`, `cached_tokens`, `compactions` | from the session's log |
| `cost_usd`, `unpriced_requests` | the cost nodwyn recorded (the provider's, or from configured prices), null when no request had one; with some unpriced it is a floor |
| `patch_bytes` | the size of the change left |
| `nodwyn`, `scheme_sha256` | the build (`git describe`) and the variant |
| `error` | why the attempt did not run to its end, when it did not |

Each attempt's directory, `OUT/LABEL/attempts/TASK-rN/`, keeps the task as
sent (`task.md`), the patch, the run's state and output, the daemon's log
and the session log under `home/data`.

## Comparing two arms

An A/B is two arms over the same manifest: a baseline, and a variant with
one thing changed. To leave a working rule out, redefine its switch in a
Scheme file (the loop's switches are in `internal/loop/*.scm`), or build the
variant from a branch with the rule removed:

```sh
printf '(define lean-empty-reminders 0)\n' > no-empty-reminder.scm
make bench BENCH_FLAGS="--tasks test/bench/tasks/commit-bench.txt --out ~/bench --label baseline --replicates 2 --jobs 8"
make bench BENCH_FLAGS="--tasks test/bench/tasks/commit-bench.txt --out ~/bench --label no-empty-reminder --replicates 2 --jobs 8 --scheme no-empty-reminder.scm"
go run ./test/bench compare ~/bench/baseline/results.jsonl ~/bench/no-empty-reminder/results.jsonl
```

The comparison pairs the tasks both arms graded, shows each task's resolved
count in each arm, counts the tasks where one arm resolved more often than
the other, and gives an exact two-sided sign test on those counts, with the
mean cost, requests, tool calls, tokens and time per attempt of each. A
task's rate is over its replicates, so replicates steady a task's rate
without counting it twice. Run the two arms at the same time of day against
the same endpoint if you can: a model's server changes.

## Its tests

`go test ./test/bench/` runs a commit-bench task end to end with no model and
no network: a two-commit fixture repository, the scripted Ollama fake fixing
the bug with `fs-edit`, the task derived, staged without history, run with
`nodwyn run`, graded by the commit's test, written and summarised; then a
variant arm against the chat-completions fake with a key, whose Scheme is
shown to load (the model that changed nothing is asked once, where the loop
without it reminds such a turn once more), and the two compared. They check that the key reached the endpoint and is on disk
nowhere afterwards. The SWE-bench path's parts (the report it reads, the
patch it submits, the image it names) are tested on their own; a SWE-bench
attempt itself needs Docker, the instance's image and a model, and is not
run by the tests.
