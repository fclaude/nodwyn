# ADR 0042: GitHub releases distribute the binaries, the apps and the books

- Status: **accepted**, as it stands on 2026-12-24 (releases were on Gitea until
  2026-10-23)
- Date: 2026-10-05
- The full text, with its amendments: `git show 5c98baef:docs/adr/0042-gitea-releases.md`

## Rule

1. **A release is started by hand**, on `main`, with a version `vMAJOR.MINOR.PATCH`
   (`.github/workflows/release.yml`). No push publishes one. The live suite may start
   the same workflow after it passes (ADR 63).
2. **The checks come first.** The workflow runs `ci.yml`, and only the job that
   publishes has a token that can write releases.
3. **Everything is built from one commit**, in a scratch copy: four portable archives
   (Linux and macOS, amd64 and arm64, without cgo), the universal macOS app, a Linux
   amd64 desktop archive (ADR 44), both books, `SOURCE.json` and `SHA256SUMS`: ten files.
4. **It is checked as downloaded.** The files go to a draft, are downloaded again, and
   `scripts/release.py verify` wants exactly those files, matching their checksums and
   built from this commit under this version. Then the draft is published.
5. **A version belongs to one commit for good.** A version that has a release or a tag
   is refused, and a published release is never replaced. A run that fails deletes
   the draft it made.
6. **Git keeps the books' LaTeX sources, never the PDFs.** Validation does not build
   the books; the release does.

`SOURCE.json` and the release's text say which parts were run and which were only
cross-compiled: the Linux amd64 builds pass the fake-model self-check, and the macOS
app's Apple silicon half prints its version on a macOS runner.

## Why

- Downloads need a home outside Git's history, and a binary and its book need one
  record of where they came from.
- Whoever can commit can change the workflow, so a pull request must not gain release
  authority: publishing runs only on `main`, after the checks.
- The macOS app is a release file because, without it, Homebrew wrapped the portable
  binary in a script: it opened the browser and had a blank icon. `mac.yml` builds
  the app on a push, when GitHub has a Mac, so a broken recipe is usually found before a
  release.
- The checks on a Mac are a workflow of their own, `mac.yml`, which nothing waits for.
  GitHub often has no Mac to give and cancels the job after fifteen minutes, so `ci.yml`
  failed with nothing wrong, and a release needed a Mac to check the app and then
  another to build it. It now needs the one that builds the file it publishes.

## Tried and dropped

- **Releases on Gitea**, with a publisher written in Python: the repository became
  public on GitHub (ADR 58).
- **A release for every commit on `main`** (`build-<commit>`): replaced by a version
  someone chooses.
- **Repairing an interrupted draft**: the next run starts again.
- **PDFs in Git**: removed from the history as well, which was rewritten and signed again.
- **A generated catalogue of the source for the books**: the books no longer printed it.

## Known limits

- Checksums find a damaged file, not a malicious publisher. Releases are not signed,
  and there is no build attestation.
- The macOS app is signed ad hoc and not notarised, so macOS refuses its first launch
  until the person allows it.
- The macOS app's Intel half and three of the four portable binaries are never run
  before they are published, and no release build opens a window.

## When it changed

- 2026-10-05: PDFs left Git; releases became manual and versioned.
- 2026-10-23: releases moved to GitHub.
- 2026-10-30: the macOS app became a release file.
- 2026-12-19: the source catalogue was deleted.
- 2026-12-24: the Mac checks left `ci.yml`.
