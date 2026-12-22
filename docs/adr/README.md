# Architecture decision records

What nodwyn does today is on one page, [the rules in force](../rules.md). A record
here says why: the rule, the reason, what was tried and dropped, and the known
limits.

One decision per file, and each says what is true now. When a decision changes, its
record is **edited in place**: the rule is rewritten, what was dropped gets a line
saying why, and git keeps the text before. No dated amendments are added. A number
is never reused, since code cites it, and a retired decision keeps its file, a few
lines long.

Records written before 2026-12-21 still carry dated amendments below the decision:
there the latest one wins. Whoever changes such a record folds its amendments in.

ADRs 2, 8, 28 and 34 cite sections of the original build plan (`§3.3`, the
bootstrap safety envelope; `§3.4`, the control plane's reference; `§4, B3`,
the bootstrap's dev tools), which `plan.md` no longer has: read it with
`git show 2f4394f^:plan.md`.

- [0042](./0042-gitea-releases.md) — Releases distribute binaries and books (amended: from Gitea to GitHub; the macOS app is a release file; amended 2026-12-19: no source catalogue)
- [0044](./0044-wails-desktop.md) — Wails owns the native window while console RPC keeps its origin and authentication

- [0001](./0001-value-representation.md) — Value representation
- [0002](./0002-log-format.md) — Log format and event kinds
- [0003](./0003-tool-calls-are-scheme-applications.md) — Model tool calls are Scheme applications
- [0004](./0004-prim-metadata.md) — Primitive metadata
- [0005](./0005-keychain-crypto.md) — Keychain crypto (amended: a keychain may have no passphrase; credentials managed in the console)
- [0006](./0006-unbound-egress-default.md) — Unbound egress defaults to deny
- [0007](./0007-scheme-scope.md) — Scheme scope: written from scratch, documented first
- [0008](./0008-llm-provider-ollama-first.md) — LLM client is a Provider interface, Ollama first
- [0009](./0009-context-and-cache-discipline.md) — Context and cache discipline (amended 2026-12-19: Anthropic caches by default, an overflow is trimmed and sent again, four retries; amended 2026-12-19: no new hand-written summaries)
- [0010](./0010-core-frontend-boundary.md) — Core/front-end boundary
- [0011](./0011-terminal-stack.md) — Terminal stack (retired 2026-12-19, with the terminal client)
- [0012](./0012-two-binaries.md) — Two binaries, always (amended 2026-12-19: the installed binary is a package)
- [0013](./0013-promotion.md) — Promotion (retired 2026-12-19)
- [0014](./0014-init-scm-convention.md) — `.nodwyn/init.scm` convention
- [0015](./0015-friction-log.md) — Friction log (retired 2026-12-19)
- [0016](./0016-fallback-is-allowed.md) — Fallback is allowed and honest
- [0017](./0017-standing-command-approvals.md) — Standing command approvals (amended 2026-12-10 and 2026-12-19: none is left, for a command or a write)
- [0018](./0018-turn-budgets-and-long-runs.md) — Turn budgets and long-running turns (implemented, unattended runs and judged approval included; amended by 0035; amended 2026-12-21: an unattended run goes on while its turns change the files)
- [0019](./0019-jev-sees-content-never-secrets.md) — Jev sees content, never secrets (amends SPEC; amended: what the judge is told about a call; what needs a plan, a chat's earlier messages, and looking)
- [0020](./0020-jev-egress-primitives-register-check.md) — Jev as egress primitives; register-check (amends plan P5; implemented, amended for the judge tools and judged approval)
- [0021](./0021-ui-after-v0.md) — A real UI after v0: daemon, protocol, clients (implemented)
- [0022](./0022-cowork-workspaces-attachments-mcp.md) — Cowork: workspaces, attachments, MCP servers (implemented; amended: a chat-completions model takes images unless it says not)
- [0023](./0023-untrusted-mcp-servers.md) — Untrusted MCP servers: isolation, pinning, fail-closed (implemented: remote servers, and contained ones in podman or docker; amended 2026-12-19: a local server can run in a work box of its own, with its own proxy and only the folders it is given; 2026-12-20: it reads only those folders wherever the workspace is)
- [0024](./0024-oauth2-credentials.md) — OAuth2 credentials: acquisition, refresh, scopes (implemented, from the console too; W5 builds on it)
- [0025](./0025-ingress-redaction.md) — Log-derived ingress redaction and buffered model output (amended 2026-12-19: replies stream, redacted piece by piece)
- [0026](./0026-the-loop-is-scheme.md) — The agent loop is a Scheme procedure
- [0027](./0027-models-and-narrowed-contexts.md) — Configured models and narrowed contexts (amended: the helpers ticked last are the next task's)
- [0028](./0028-scratch-directory.md) — A scratch directory beside the repository (amended: in the data directory, excepted from the denylist; then in the system's temporary directory, outside the protected ones)
- [0029](./0029-optional-tool-parameters.md) — Optional tool parameters
- [0030](./0030-one-app-three-ways-to-reach-it.md) — One app, three ways to reach it: desktop, browser, phone (amended: a computer nobody sits at, where devices pair by invitation and the person signs in with a passkey; another nodwyn links as a device, ADR 54; this computer's sign-in makes no passkey and is no cookie; the first launch on macOS is Open Anyway)
- [0031](./0031-renamed-to-nodwyn.md) — The project is renamed nodwyn
- [0032](./0032-working-habits.md) — The default loop: one loop that says little, who answers decides its prompt and tools, and one table of what was tried and what it showed
- [0033](./0033-go-126-base.md) — Go 1.26 is the base
- [0034](./0034-sessions-in-git-worktrees.md) — Sessions in git worktrees (partly implemented: a session in a worktree from the console)
- [0035](./0035-chat-is-the-way-to-work.md) — A chat is the way to work, and it asks less (amends 17, 18, 30; amended: `approval.commands = "judge-auto"` lets the judge answer security confirms about commands; who answers commands answers all of them, and each task chooses its own)
- [0036](./0036-agents-md-in-the-system-prompt.md) — A repository's AGENTS.md joins the system prompt (amended: the lean prompt carries it too; amended 2026-12-19: CLAUDE.md, nested files named, the person's own AGENTS.md)
- [0037](./0037-validate-before-done.md) — Work on nodwyn is validated before it is called done (amended 2026-12-19: the source catalogue is gone; 2026-12-19: make check)
- [0038](./0038-several-edits-in-one-call.md) — fs-edit takes several edits to one file in one call
- [0039](./0039-named-archived-deleted-tasks.md) — Tasks are named, archived and deleted, and listed by folder, named by the model in its first reply (amends 2; amended 2026-10-23)
- [0040](./0040-a-conversations-model-is-a-choice.md) — A conversation's model is a choice
- [0041](./0041-model-providers-and-efforts.md) — Providers, models and efforts are chosen in the console (amends 8, 40; amended: a model's settings are its own; its list is asked with its key and its reply cap comes out of its context; what providers publish fills what an entry leaves unset; the judge's model settings sit with the models'; Anthropic and Baseten are providers to choose; a relay's report that its provider failed is retried; a new task starts on the choices made last, kept by the daemon)
- [0043](./0043-fs-edit-works-on-the-text-the-model-reads.md) — fs-edit works on the text the model reads, so a line with a credential on it can be edited (amends 25, 38)

- [0045](./0045-project-trust-and-security-boundaries.md) — User-owned project trust, executable identity, credential transport settings, keychain bounds and persistence, and canonical project paths
- [0046](./0046-the-judge-is-a-providers.md) — The judge is a provider's: Jev or OpenAI's Decisions API, chosen in Settings, with `[jev]` become `[judge]` and one set of judge primitives, `judge-yes-no`, `judge-score` and `judge-choice` (amends 19, 20, 41) (amended 2026-12-19: the judge leaves the loop: it answers no confirm, `approval.commands`, judged runs and the plan gate's judging are gone, and it stays a tool for Scheme)
- [0047](./0047-a-tasks-judge-is-a-choice.md) — A task's judge is a choice beside its model, a ChatGPT plan's sign-in is no judge, its model is not typed, and Settings is tabs with one for the judge (amends 30, 41, 46; amended: Settings is five tabs, saves one way, and has one place for each thing)
- [0048](./0048-experimental-terminal.md) — A terminal for the model, experimental and unguarded: `term-open` and five more primitives, on a pseudo-terminal and an emulator, behind `[experimental] terminal`; temporary, to measure what it is worth before making it safe (amended 2026-12-19: every session has the terminal; amended 2026-12-21: five of its tools wait for a terminal)
- [0049](./0049-scheduled-tasks.md) — Scheduled tasks, one task each, whose runs start from a handover, with a log index read from the end; a task's limits are its own, none unless set (amended 2026-10-27) (amends 18, 34, 9; implemented: turn limits, worktree bases, log index, console history, scheduler and console management, and since 2026-10-17 rules for its timing said in the daemon's words, with recent runs; login startup built as ADR 53's slice 0; amended: Home kept Limits as it was left, until a task's limits became its own)
- [0050](./0050-retrieval.md) — Retrieval (accepted; the conversation, the repository and earlier tasks implemented): `index-search` over a project index of the repository kept in nodwyn's data directory and shared by worktrees, the conversation and, when the person allows it per project, earlier tasks; `index-update` and `recall`; embeddings when a model is chosen for them (amends SPEC's Memory, 2, 22, 32)
- [0051](./0051-task-memory.md) — Task memory: a card per turn and the notes compaction writes, kept with the words of the log's events beside each log as `<id>.mem`; `index-search` shows what it finds under its turns, and `recall` of a turn's message shows its card; vectors from a small shipped model, model-written summaries and the console later (amends 9 and 50; partly implemented: cards, notes and their words); console keyword search and focused turn history implemented
- [0052](./0052-the-console-installs-on-a-phone.md) — The console installs on a phone as a web app: a manifest, icons and a service worker that caches nothing, and notices shown through it, also while nodwyn is closed (amended 2026-12-21: Web Push from the daemon to a paired browser that asked for it, in fixed words) (amends 30; several hosts in one app is ADR 54)
- [0053](./0053-workflows.md) — Workflows: a trigger (a timetable, an event polled through the guard, Run now), filters, an instruction with the event attached as data, runs going to one task or one per subject, and an outbox for outward actions (amends 49, 30; implemented: the timetable, as ADR 49's amendment of 2026-10-17, slice 0: a login item, the daemon's desktop notices, locked keys said on Home, slice 2: the Workflows page and a daily spend limit, slice 3: workflows that watch pull requests or a command, slice 4: the outbox, slice 5: email through Gmail, and slice 6: the TUI and the command line; the rest not built; amended 2026-12-19: workflows that watch a source and the outbox removed, unused beyond fakes, timetables kept)
- [0054](./0054-several-hosts-in-one-window.md) — Several hosts in one window: this computer links to another nodwyn as a device of its console, with an invitation made there, keeps the token in its keychain bound to that host, and relays a console's socket to it through its daemon; the sidebar by host, Needs you across hosts, Runs on, Hosts and Add a host (amends 30, 52; implemented; amended: a link that is the person's changes the host's limits, models, default model and default judge, and, after a second click, its approvals and Google Docs uploads, not its policy, its judge's tuning or its providers, unless the host is started with `--no-link-settings`, and never holds a touch; and, from 2026-10-27, the sidebar starts every host folded, this browser remembering the hosts opened; a phone's home host, the TUI and line mode not built; amended 2026-11-15: terminal invitations default to owner access, existing links are authorised in place after destination confirmation, and sensitive setup retains its passkey checks)
- [0055](./0055-sandbox-mode.md) — Sandbox mode: `nodwyn run --sandbox container` declares the machine a disposable sandbox, as a benchmark's task container is; its tools reach any path but nodwyn's own directories and credential files, what its commands start in the background keeps running, it needs no git repository, and it is unattended and auto-approved; a turn that ends on the model's word is asked once to check its result, and the same call four times in a row warns rather than stops (amends 17, 18, 28, 32)
- [0056](./0056-managed-child-apps.md) — A managed service for children's apps (withdrawn 2026-11-21, never deployed)
- [0057](./0057-read-only-calls-run-together.md) — A batch of read-only calls (`fs-read`, `fs-list`, `fs-find`, `index-grep`, `outline`, the git tools) runs concurrently, its budget reserved and its results recorded in the order of the calls; any other batch runs in order (amends 18 and 38)
- [0058](./0058-apache-licence-and-public-repository.md) — Apache 2.0, and a public repository on GitHub
- [0059](./0059-website-on-github-pages.md) — A website on GitHub Pages, built from the docs: a guide for the console, standalone and server use, and the repository's docs as the reference
- [0060](./0060-windows-through-wsl2.md) — Windows through WSL 2 and a Windows browser; route documented, native port deferred, WSL acceptance gate and integration not built

- [0061](./0061-platform-test-runner.md) — Platform-weighted process sharding, a non-race iteration command, and race acceptance before pushes
- [0062](./0062-the-task-browser.md) — The task's web browser: Raulí's tools as `browser-NAME` primitives across the guard, driving a headless Chromium that reaches only `[browser] sites` in config.toml, through Raulí's request filter and an egress proxy in nodwyn's process; an action on a page asks only with the work box off, pages are `external:web`, screenshots, logins and the live view come later (amends 7, 23)
- [0063](./0063-live-model-checks.md) — Live model checks: `test/live` behind a `live` build tag, run only by the Gitea runner nightly or `make live` against an endpoint its secrets and variables name, through a recording proxy so nothing kept names the endpoint; scenarios check files, logs and what was sent, never wording
- [0064](./0064-the-iphone-app.md) — The iPhone app: a SwiftUI client of the console's bridge in `ios/` that pairs by invitation, replicates the console's screens and transcript, and signs in with the person's passkey where the console names it (`nodwyn ui --apple-app`), and is built with the builder's own team; no background notices (amends 52)
- [0065](./0065-work-runs-in-boxes.md) — The model's work runs in a box: every command, background process and terminal in an operating-system sandbox (Seatbelt on macOS, bubblewrap on Linux) that reads the system and the workspace, writes the whole workspace (amended 2026-12-17: only git's hooks and configuration and nodwyn's own state stay read-only; amended 2026-12-18: the file tools ask about a write only there), and reaches the network through the session's proxy alone; nothing in it is asked, a host the project was not allowed waits for the person or the judge (`approval.network`), no box means no commands, and the browser goes on the DevTools pipe with localhost meaning the box (amends 2, 17, 35, 48, 55, 62; amended 2026-12-19: one workspace policy for the file tools and the box; a box apart for a local MCP server, and on macOS a box reads other processes' environments; amended 2026-12-21: a folder without git has undo and review)
- [0066](./0066-held-results.md) — A result can be held unread: `hold` runs a tool call and keeps its result by id, `held-check` has the judge screen it for text that tries to direct an agent (or answer a question about it) without the model reading it, and `held-read` reads it unless the screen flagged it; offered where the judge's tools are (amends 20; amended 2026-12-19: experimental, and off)
- [0067](./0067-the-terminal-ui-is-removed.md) — The full-screen terminal client is removed: line mode is the terminal client and the console the rest, as every RPC method the TUI called has another client (amends 11, 21, 30)
- [0068](./0068-one-current-reference.md) — One current reference (the manual), one page of rules in force, records edited in place, and history kept as history
- [0069](./0069-the-benchmark-is-in-the-repository.md) — The benchmark is in the repository: `test/bench` (`make bench`) runs `nodwyn run` on commit-bench commits and SWE-bench Verified instances, grades each by the commit's tests or SWE-bench's evaluation, and writes results as JSONL with a summary and an A/B comparison (a variant's Scheme or build, an exact sign test); the endpoint comes from `NODWYN_BENCH_*`, and nothing committed or kept to share names it (amends 32) (amended 2026-12-21: everyday tasks on documents, spreadsheets and folders, graded by code that reads the folder, and a variant with the prompt and tools of a session a person answers)
- [0070](./0070-documents-with-nothing-installed.md) — Documents with nothing installed: PDF read by PDFium as WebAssembly in the binary, sandboxed and bounded, never `pdftotext`; `fs-read` reads the documents in the folder, through the checks of any read, and the file tools refuse to write one as text; `doc-export` writes Markdown to `.docx` itself, pandoc staying for the other formats; a scan goes to a model that takes images as its pages, after the confirm an image has, or is read here by `tesseract` where installed; the console opens a task's documents as pictures, tables and text the daemon made (`document.preview`) (amends 22)
- [0071](./0071-a-folder-and-its-models-carry-a-label.md) — A folder and its models carry a label: a task that can read a labelled folder asks only models with the label, checked by the host before a request is sent, and may hand work to any of them; `local` also closes the network, with nobody asked (amends 27, 47, 65)
