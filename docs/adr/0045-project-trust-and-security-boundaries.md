# ADR 0045: User-owned project trust and bounded security boundaries

- Status: **accepted**, as it stands on 2026-12-22; part 4 was dropped
- Date: 2026-10-06
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0045-project-trust-and-security-boundaries.md`

## Rule

(The numbers are the original decisions'. 4, on approving commands by executable, is
under "Tried and dropped".)

1. **A repository's startup code runs only after a person has reviewed it.** Whoever can
   commit writes `.nodwyn/init.scm`; that grants nothing.
   - Trust names one revision: a hash of `init.scm` and `allow.toml`, a missing file
     included. It is kept in `trusted-projects.json` in the person's configuration
     directory, which the model's tools cannot write. No Scheme primitive grants it.
   - `allow.toml` grants nothing now (ADR 17). It still counts in the revision, so that
     trust given earlier stays good.
   - The bytes that were checked are the bytes that run.
   - A person grants trust with `nodwyn trust` at a terminal, or in the console on a
     device signed in with their passkey, after a touch. Both show the two files whole
     and accept only the revision shown. The console does not offer a file over 256 KiB
     for trust, since it cannot be read whole there.
   - This computer's own console, and a device paired by invitation, cannot grant it.
2. **Any change to either file asks for a new review**, at start, resume and reload. A
   task's worktree has its repository's trust only while its two files are the same as
   the revision trusted. Revoking does not stop code already loaded: restart the task.
   When the optimiser edits `init.scm`, the edit is kept and waits for the review.
3. **Trust is a decision about code, not a sandbox.** Files that `init.scm` loads or runs
   are not in the hash, so read them too. It runs as the person, through the guard.
   Questions are answered no while it loads, but what needs no question, such as a write
   in the folder, happens.
5. **A key travels only over HTTPS**, except to this computer. The person can allow
   plain HTTP with `policy.allow_insecure_http`, off by default, in `config.toml` or
   Settings. Scheme cannot. It relaxes nothing else: bindings, redirects and certificate
   checks stay, and so do the separate rules for connected tools and OAuth addresses.
6. **A keychain file is checked before it costs anything.** It must be a regular file of
   at most 16 MiB, whose key-derivation settings are bounded: time 1 to 10, threads 1 to
   16, memory at most 256 MiB, and time × memory at most 512 MiB. A save writes a new
   file with a random name, syncs it, renames it and syncs the folder. If the save after
   an OAuth refresh fails, the new token stays in memory and the error is reported.
7. **A project is its real path**, links resolved. Workspaces, connected tools, notes,
   kept versions and earlier tasks share that identity. Two registered names for one
   folder are refused until the person keeps one, because merging them would merge what
   they may reach.

**The denylist judges the file a path reaches** as well as the name written, ignoring
case.

## Why

- A review reproduced each of these: a cloned repository approved its own startup code
  through its own `allow.toml`; a key went to a remote server over plain HTTP; a bad
  keychain header crossed into the key derivation and crashed it; and on macOS `/tmp`
  and `/private/tmp` split one project's settings in two.
- Granting trust is running someone else's code as the person, so it needs a sign-in no
  web page can borrow. This computer's console was signed in by a cookie that the browser
  sent to every server on the machine, a task's own dev server included. The sign-in is
  no longer a cookie (ADR 30), and the grant stays the passkey's so that no later leak
  of it grants trust.
- For the same reason, an invitation that can register a passkey is made only in a
  terminal or on a device already signed in with one. Before that, the cookie could make
  such an invitation, and the device it let in could then grant trust.
- The console grants trust at all because a computer nobody sits at needed an SSH
  session for every project.
- The refreshed token is kept because the provider may already have cancelled the old
  one. If only the last folder sync fails, the save is reported as uncertain and is not
  undone, since the file already has the new key.
- The denylist follows links because `notes.md` pointing at `.env` was read, and it
  ignores case because macOS opens `.env` for `.ENV`.

## Tried and dropped

- **4. Command approvals bound to the executable's real path**, so that a repository's
  own `git` did not inherit an approval of `git status`. Nothing approves commands in
  advance now: they run in the work box (ADR 65).
- **Copying notes kept under a path's old spelling.** This one-time migration was
  removed on 2026-12-19. Notes it never reached are not found any more.

## Known limits

- The hash covers two files. A trusted `init.scm` that loads another Scheme file runs
  whatever that file says later.
- With plain HTTP allowed, anyone on the route can read or change keys and content.
- Tests do not simulate a loss of power during a save.

## When it changed

- 2026-10-17: a device signed in with the person's passkey can review and grant trust;
  this computer's console cannot.
- 2026-10-19: that passkey can no longer be made from this computer's console.
