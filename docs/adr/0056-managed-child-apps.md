# ADR 0056: A managed service for children's static apps

- Status: **withdrawn** 2026-11-21, never deployed
- Date: 2026-10-24

A second program, `nodwyn-kids`, let children build small web pages under a fixed
policy, with daily limits and a parent's passkey. It was removed because nobody used
it, and because every change to the core had to carry a second set of authority
rules. What it changed in other records applied only to its own sessions.

The full text: `git show 5872c3d1:docs/adr/0056-managed-child-apps.md`.
