# ADR 0061: Iteration omits race instrumentation; acceptance retains it

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-11-02
- The full text, with its amendments: `git show 5c98baef:docs/adr/0061-platform-test-runner.md`

## Rule

1. **`make test` runs the whole suite without the race detector; `make test-race` runs it
   with.** `make accept`, `make validate` and CI use the second, and a failed race run
   stops before the exfiltration suite. Before a push, `make validate` runs after the
   last edit. No git hook is installed for it.
2. **The slow packages are split into separate processes** (`scripts/test.py`), balanced
   by timings recorded for each system in `scripts/test-weights`. The timings only
   schedule. The list of tests comes from Go each time, and a test that is missing,
   run twice or incomplete fails the command. So old timings lose no test.
3. **Explicit Go flags, and the unsharded targets, use plain `go test`.** Splitting
   changes which tests share a process, so an order-dependent failure needs that way
   to be looked into.
4. **How much runs at once is limited** by the number of CPUs (from 2 to 32), and by
   `NODWYN_TEST_JOBS` where memory is short. GitHub sets it to 2. Gitea works it out
   from its memory limit: 3 GiB for each process, after 2 GiB for the rest.
   `NODWYN_TEST_PROGRESS=1` prints what is running and the memory left.
5. **On macOS the scratch files go to a private RAM disk** of 2 GiB, made and removed by
   the command, when 6 GiB of memory can be had. Otherwise it says so and uses the
   disk. `NODWYN_TEST_RAM=off` turns it off. Logs and results stay outside.
6. **The RAM disk is handled as something that could be another's.** The device, its size,
   its owner and its helper process are checked before it is formatted and again
   before it is detached, since device names are reused. It is never detached by force. It
   is mounted under a directory only this account can enter, because a new HFS+ volume may
   ignore ownership. A clean-up that fails, or a device that cannot be
   identified, fails the command.
7. The whole run has a deadline of 15 minutes, stops only processes it can identify as
   its own, and keeps the logs.

## Why

- The race suite took about 55 seconds on a Linux desktop and 247 on a Mac. macOS spends
  much of that copying memory when Go starts a process from a large heap, and several
  long packages ran their tests one after another. Split, it took about 19 and 42.
- The owner asked for a faster command while working. Changing only `make test` would
  have weakened the validator without a word, so acceptance names the race run
  itself.
- On the Mac the RAM disk took the suite without the race detector from 41 seconds to 20.
  On a Linux machine whose `/tmp` was already in memory, the difference was 6%.
- Memory has its own limit because the kernel killed the 8 GiB Gitea runner's tests
  twice with five processes at once. Lowering the CPU count instead put more
  tests in each process, and one passed 3 GiB.
- Four GitHub jobs reached their 45-minute limit without a log to download, so progress
  is printed as it runs, and a new push to `main` cancels an older one's checks.

## Known limits

- The normal test command needs Python 3.9 or later.
- A hard kill leaves the RAM disk attached. The receipts kept with the logs say which
  one it is.
- The figures are from November 2026 and one revision each. They explain the choice and
  promise nothing for later code.

## When it changed

- 2026-11-02: the RAM disk on macOS, the same day.
- 2026-11-17: `NODWYN_TEST_JOBS`, for the Gitea runner.
- 2026-11-22: GitHub runs two at a time and prints progress.
