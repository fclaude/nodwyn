# ADR 0013: Promotion

- Status: **retired** 2026-12-19
- Date: 2026-09-20

A build had to pass every check, and a scripted session of its own, before
`make promote` made it the `nodwyn-stable` that edited this repository. It went
because each part runs elsewhere now: the checks in CI and `make validate`, the
scripted session (`make selfcheck`) in the release build (ADR 42). The binary that
edits this repository comes from a release or a package (ADR 12).

One choice outlived it: the scripted session talks to a fake model, so that building
nodwyn costs nothing and needs nothing outside the checkout.

The full text: `git show 5872c3d1:docs/adr/0013-promotion.md`.
