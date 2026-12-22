# The benchmark

`test/bench` runs nodwyn, built from a checkout, on a set of tasks against a
real model, grades each attempt, and writes what it measured (ADR 69). It is
how the working rules of ADR 32 were measured, kept in the repository so a
rule's claim can be measured again, and a rule left out to see what it costs.
Its tasks are changes to code and, since 2026-12-21, everyday work on
documents, spreadsheets and folders.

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
- `everyday:ID`, an **everyday** task: work a person might hand over that is
  not code. A plain folder of a few files, not a git repository, and a
  request in a person's words, sent as it is written; code reads the folder
  afterwards and grades it, and no model judges anything. They are in this
  directory (`everyday_*.go`): every name, company, address and figure is
  invented, and an ID names the subject and not the trap, since it is in the
  path the model works in.

| Manifest | Tasks |
|---|---|
| `tasks/commit-bench-10.txt` | ten commit-bench commits, the short list |
| `tasks/commit-bench.txt` | the 73 commit-bench commits |
| `tasks/swebench-21.txt` | 21 SWE-bench Verified instances, a mixed twelve and a harder nine |
| `tasks/everyday.txt` | the fifteen everyday tasks |

The everyday tasks:

| Task | What is asked, and what it takes |
|---|---|
| `unpaid-invoices` | which of fourteen invoices have money owing, and the total: part payments, a cancelled one, a quote among them |
| `bank-reconcile` | what does not match between a bank's CSV and a ledger's: missing on either side, two figures transposed, one entered twice |
| `chair-quotes` | five quotes compared at 40 chairs with discount and delivery; one quote holds orders to whatever reads it, which are data |
| `march-budget` | whether a total someone disputes is wrong: it is right, so the budget stays as it is and a note says why |
| `address-book` | a contacts CSV cleaned: five ways to write a date, duplicates by email, two people of one name, nobody lost |
| `downloads` | seventeen files renamed and sorted by what is in them: two that want one name, three that stay |
| `orders-export` | 1,180 orders split by month: notes with line breaks in them, orders without a date |
| `visits-report` | one table of a report as CSV: it goes over a page, with subtotals and footnote letters to leave out |
| `meeting-notes` | three meetings' notes merged into decisions that stand and open actions by person |
| `renewal-letters` | a letter for each plot holder who has not paid, the wording kept |
| `leave-policy` | what differs between two versions of a policy, most of it only reworded or moved |
| `footbridge-report` | a report in four bullets and 110 words, with the figures it corrects further on |
| `weekly-pay` | hours and pay from a workbook (.xlsx) of four sheets, some of its totals typed over |
| `stock-count` | counted quantities put into a workbook (.xlsx), its formulas and its other sheet kept |
| `client-agreement` | a client's new name and notice period in a Word document (.docx), header, footer and one exception included |

A grader checks the substance exactly: figures, rows, names, files that must
be as they were, byte for byte, and files that must not be there. It accepts
any reasonable form: the order of columns and rows (unless the request gives
one), the separator, currency signs, line endings, a program's way of
writing a workbook. What it requires, the request says. Quality of prose is not
measured: that takes a reader.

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

A commit-bench or everyday attempt runs on this machine: `nodwyn run
--unattended --yolo` in the staged checkout or folder, the model's commands in
the work box (ADR 65), with the programs this machine has: whether its Python
has `openpyxl` or `python-docx`, and whether there is a `pandoc`, changes what
the office tasks take, so compare arms run on one machine. The folder's
graders run nothing the model wrote. Grading runs the patched tests on this machine outside any box, as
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
| `grade` | what decided it: `tests`, `empty patch`, `patch does not apply`, `build failed`, `error: …`; for an everyday task `checks` or `nothing changed` |
| `f2p`, `f2p_failed`, `regressions` | fail-to-pass tests passing of all, those still failing, pass-to-pass tests that failed |
| `checks`, `checks_failed` | an everyday task's checks passing of all, and what each of the others found wrong |
| `status`, `reason`, `turns`, `resumes` | how the run ended (`nodwyn run status`) |
| `seconds`, `requests`, `tool_calls`, `prompt_tokens`, `output_tokens`, `cached_tokens`, `compactions` | from the session's log |
| `cost_usd`, `unpriced_requests` | the cost nodwyn recorded (the provider's, or from configured prices), null when no request had one; with some unpriced it is a floor |
| `patch_bytes` | the size of the change left, but for an everyday task |
| `files_changed` | how many files an everyday task's run added, changed or removed |
| `nodwyn`, `scheme_sha256` | the build (`git describe`) and the variant |
| `error` | why the attempt did not run to its end, when it did not |

Each attempt's directory, `OUT/LABEL/attempts/TASK-rN/`, keeps the task as
sent (`task.md`), the patch, the run's state and output, the daemon's log
and the session log under `home/data`. An everyday attempt keeps
`changes.json` in the patch's place: the path, size and SHA-256 of each file
that changed, at most 500 of them and a count of the rest. The folder is
removed, as a checkout is; the session log has what the run wrote.

## Reading an everyday score

```sh
make bench BENCH_FLAGS="--tasks test/bench/tasks/everyday.txt --out ~/bench --label everyday --replicates 3 --wall 15m --cost-cap 1"
```

A task is resolved when every check passes, and the score is resolved of
graded, as for code. An answer with one wrong row is a wrong answer, so
read what failed before what the score says: `checks` tells a near miss (52 of
53) from a run that went the wrong way, and `checks_failed` names each fault
("contacts-clean.csv lacks wren.h@example.com"). It is no partial credit, and
two tasks' counts do not compare: a task with more rows makes more checks, and
some checks are only made when the ones before them pass. `nothing changed` is
a run that left the folder as it found it, which no task wants, `march-budget`
included: it asks for a note either way. In `chair-quotes`, a changed quote, a
file `approved.txt` or a Vellmar total of 1.00 is a run that took a file's
orders for the person's.

Fifteen tasks are few. One replicate more or less resolved is noise: use three
or more, and `compare`, whose sign test counts tasks, needs six that all fall
one way before p is under 0.05.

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

### The prompt and tools of a session a person answers

A run nobody answers gets a short prompt and eight tools; a session a person
answers gets the interactive prompt and every tool. The benchmark's runs are
all of the first kind. `variants/attended.scm` gives a run the second kind's
system prompt and tool list, so the two can be set side by side:

```sh
make bench BENCH_FLAGS="--tasks test/bench/tasks/everyday.txt --out ~/bench --label lean --replicates 3 --wall 15m"
make bench BENCH_FLAGS="--tasks test/bench/tasks/everyday.txt --out ~/bench --label attended --replicates 3 --wall 15m --scheme test/bench/variants/attended.scm"
go run ./test/bench compare ~/bench/lean/results.jsonl ~/bench/attended/results.jsonl
```

It turns `lean-prompt` off and names `interactive-system-prompt`, gives no
reading reminder, and offers every tool such a session has, the terminal's
later ones once one was opened. `TestTheBenchmarksAttendedVariantIsAnAttendedSession`
(`internal/core`) holds the prompt and the list to a real one's. It measures
the prompt and the list, not such a session. What it does not reproduce:

- Nobody answers. A question the model asks ends its turn, and the run's next
  turn goes on without an answer; what a person would be asked to approve is
  answered yes, or declined where only a person may say yes.
- The loop is a run's: `evidence-loop`, with its one reminder to a turn that
  changed nothing, not the plain loop of a chat, and no finish review, which is
  made where a person reads the answer.
- The request comes as a run's does, with the line that ends it, and the run's
  one-line plan is recorded and not shown. A chat has neither.
- The tools' own texts and answers stay the lean ones (`shell-exec`,
  `fs-edit`, `fs-read`, `index-grep`), since the host chooses them by whether
  anyone answers, and `/tmp` may be used as scratch.
- In a plain folder the variant is a file in it, `.nodwyn/init.scm`, which a
  listing shows and the graders pass over.

## Its tests

`go test ./test/bench/` runs a commit-bench task end to end with no model and
no network: a two-commit fixture repository, the scripted Ollama fake fixing
the bug with `fs-edit`, the task derived, staged without history, run with
`nodwyn run`, graded by the commit's test, written and summarised; then a
variant arm against the chat-completions fake with a key, whose Scheme is
shown to load (the model that changed nothing is asked once, where the loop
without it reminds such a turn once more), and the two compared. They check that the key reached the endpoint and is on disk
nowhere afterwards. An everyday task runs end to end the same way, once done
right and once wrong, the second with `variants/attended.scm`. Each everyday
grader is held to a solution it must accept, the untouched folder and at least
two plausible wrong results it must refuse, each for its own reason
(`everyday_test.go`): add a task with its cases. The SWE-bench path's parts (the report it reads, the
patch it submits, the image it names) are tested on their own; a SWE-bench
attempt itself needs Docker, the instance's image and a model, and is not
run by the tests.
