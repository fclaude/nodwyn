# ADR 0069: The benchmark is in the repository

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-12-19
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0069-the-benchmark-is-in-the-repository.md`

## Rule

1. **The harness is `test/bench`** (`make bench`): it makes the attempts of one arm,
   summarises an arm and compares two. It drives `nodwyn run` as a script does, so it
   measures what a person runs. Only a person starts it, since each attempt costs what
   the endpoint charges. Its own tests use the fakes and are part of `make test`.
2. **Three kinds of task.**
   - `commit:HASH` replays one of this repository's commits from its parent. The commit's
     message is the task and its changed Go tests are the grade.
   - `swebench:INSTANCE` runs in the instance's own image, in sandbox mode (ADR 55), and
     SWE-bench's own evaluation grades it. Only identifiers are committed; the text is
     read from its public source at run time.
   - `everyday:ID` is a plain folder of documents or spreadsheets with a request in a
     person's words. These are written here and invented, names and figures alike.
     Workbooks and Word files are made from text when a task is staged.
3. **Nothing committed names the owner's machines.** The endpoint comes from
   `NODWYN_BENCH_*`, and anything else from a file outside the repository. The results
   kept to share name neither the endpoint nor its model. The key is bound to the endpoint's
   host, in a keychain deleted with the attempt. `--out` is refused inside the
   repository, because session logs may name the address.
4. **Code grades, and no model does.** An everyday grader checks the substance exactly and
   accepts any reasonable form, and the request states all it requires. Its tests must
   show that it accepts a solution and refuses the untouched folder and at least two
   plausible wrong results. It reads Office files with a reader of its own, since one
   shared with the agent would share its mistakes.
5. **An A/B is two arms.** A variant is a Scheme file added to each checkout, or a nodwyn
   built from another one. `compare` pairs the tasks both arms graded and gives an exact
   sign test on the tasks, not on the attempts.
6. **`variants/attended.scm`** gives a run the prompt and tools of a session a person
   answers. It is a variant and not a mode, so `run` stays what is measured. A test
   holds it to the real ones, and `test/bench/README.md` lists what it leaves out.
7. **A checkout's own Scheme is trusted for its attempt**, in the attempt's configuration
   and nowhere else. The person chose the task, and the harness already runs that
   commit's tests on the machine, so this gives it nothing new. Without it, a project
   whose rules are in `init.scm` would be measured as nobody runs it.

## Why

- The working rules of ADR 32 each name the measurement they came from. The harness that
  made them was on one machine, beside its addresses and model names, so nobody could
  check a rule or see whether it still pays on today's loop.
- nodwyn is also handed documents and folders, and the prompt and tools of a session a
  person answers were chosen without a measurement. The everyday tasks and the
  attended variant make both measurable.

## Known limits

- The model's commands run in the work box (ADR 65), but grading a commit task runs the
  patched tests outside any box. Run it where the model's code may run.
- Few tasks tell little. One attempt more or less is noise, and the sign test needs six
  tasks that all fall one way before p is under 0.05.
- How well a text reads is not measured, since only a reader can judge it.
- A commit that changes no Go test has no grade.
- The office tasks depend on the programs the machine has, so compare arms run on one.
- Not built: commit tasks in a container, the full list of 121 SWE-bench tasks that ADR
  32's older rows used, and starting or stopping the model's server.

## When it changed

- 2026-12-21: the everyday tasks, and the attended variant.
