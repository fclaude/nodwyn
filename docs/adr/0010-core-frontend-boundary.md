# ADR 0010: Core/front-end boundary

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-20
- The full text, with its amendments: `git show 5c98baef:docs/adr/0010-core-frontend-boundary.md`

## Rule

**The core knows nothing of terminals, sockets or pages.** `internal/core` and all it
imports show a session as one type, `core.Session`: a client sends text, reads one
stream of events, answers questions, stops a turn and closes. What a person sees is an
event, and the recorded ones are the log's own records. Stream fragments and questions
are events too, and are not logged.

**Front-ends live under `internal/frontend/`.** `scripts/lint-boundaries.sh` fails CI
when a package outside it, `cmd/` and `test/browser/` depends on one, even indirectly,
or on a terminal library. What a front-end needs and the core cannot say is a gap to
close in the core, not to reach round.

**A record is one step.** Writing the log, keeping the event for the window and sending
it to the client happen under one lock, so all three have the same order.

**An answer says who gave it.** The transport supplies the actor, and the core records
it as a word. Each question has a random identifier, never used again after a resume. A
secret is answered apart from the others, as bytes. An answer is checked against a
cancelled turn twice: as it is delivered, and by the turn before it acts.

**A client can save a binding but not write one.** It names a waiting question, and the
core saves the exact row that question proposed: this class of key, host, method and
position. Security questions have none to save. The request and its outcome are
recorded, and the call is refused if the save fails. No Scheme and no tool can do this.

**The bindings file is the authority, its absence included.** Every session reads it
again before anything is sent. A file that does not parse refuses the call, even where
an unbound key would only be asked about. nodwyn adds rows without rewriting the rest,
under a lock, and refuses to replace a link.

**"Don't ask" is turned on only through the daemon's protocol** (ADR 17), which the same
script checks.

**A person's `:eval` is a turn like any other**: recorded, stoppable, and never beside
another turn. Its text and its result do not enter the model's conversation.

## Why

- The console, line mode, unattended runs and the iPhone app drive the same core, and the
  guard never knows which one is attached.
- With the steps of a record apart, six writers in a three-second test delivered hundreds
  of events out of order. A client that subscribed then could lose one for good
  (`TestConcurrentRecordsKeepOneOrder`).
- An `init.scm` runs with the person's origin. If Scheme could save a binding or stop the
  questions, a repository could.

## Known limits

- A client that stops reading blocks the session, and everything that records in it.
- A binding names a host, not a port, a path or a scheme.
- An editor that does not take the bindings file's lock can lose a race with nodwyn. The
  content is compared just before it is replaced, which narrows the gap and does not
  close it.
