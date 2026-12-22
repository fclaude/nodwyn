# ADR 0058: Apache 2.0, and a public repository on GitHub

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-10-23
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0058-apache-licence-and-public-repository.md`

## Rule

1. **The licence is Apache 2.0.** `LICENSE` is the standard text, and `NOTICE` names the
   copyright holder and what comes from others. A contribution is licensed the same way
   by section 5, so there is no contributor agreement. Source files carry no header;
   one goes in a file that is copied elsewhere.
2. **GitHub is the home.** `github.com/fclaude/nodwyn` is the module path. GitHub runs the
   checks for every push to `main` and every pull request, and makes the releases
   (ADR 42), the website and the macOS app.
3. **A Gitea mirror runs its own checks** (`.gitea/workflows`): acceptance, the
   release builder's tests, the vulnerability scan, the portable builds and the
   website. It also runs the live suite (ADR 63). The runner's label is a repository
   variable, so the public tree names no private machine.
4. **The public history was rewritten once, before it was published.** Private host
   names, home paths and machine names were replaced in files and messages, two old
   binaries were dropped, only `main` was kept, and every commit was signed again. The
   signatures attest to the rewritten commits. Commit hashes in the documents name
   those.
5. **Outsiders get the usual files**: `CONTRIBUTING.md`, `SECURITY.md` (private reports,
   and what is and is not promised about secrets), `CODE_OF_CONDUCT.md`, and templates
   for issues and pull requests. The README is for a newcomer.
6. **The model catalogue carries its source's licence.** `models.json` is a snapshot of
   models.dev's data (MIT); `nodwyn licenses` prints the notice.

## Why

- Published code without a licence can be read and not used.
- Apache 2.0 is permissive, as Brote's licence is, and grants patents explicitly. That
  suits a tool people hand their credentials to, and one they want to use at work.
- Headers in every file would be noise: one licence covers the repository.
- Gitea reads `.github/workflows` when it has no directory of its own, and its jobs then
  waited for runners that only GitHub has.

## Known limits

- Releases are not signed. Checksums find a damaged file, not a malicious
  publisher. Build provenance would be the next step, if people want it.
- No package for any Linux distribution, and no native Windows build (ADR 60).

## When it changed

- 2026-11-03: the Gitea mirror got checks of its own.
