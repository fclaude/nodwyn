# Architecture decision records

What nodwyn does today is on one page, [the rules in force](../rules.md). A record
here says why: the rule, the reason, what was tried and dropped, and the known
limits.

One decision per file, and each says what is true now. When a decision changes, its
record is **edited in place**: the rule is rewritten, what was dropped gets a line
saying why, and git keeps the text before. No dated amendments are added. A number
is never reused, since code cites it, and a retired decision keeps its file, a few
lines long.

The text before the records were rewritten, every amendment included, is at commit
`5c98baef`: each record gives the command that shows its own. The original build plan
is at `git show add368d6^:plan.md`.

- [0042](./0042-gitea-releases.md) — GitHub releases distribute the binaries, the apps and the books
- [0044](./0044-wails-desktop.md) — Wails owns the native window while console RPC keeps its origin and authentication

- [0001](./0001-value-representation.md) — Value representation
- [0002](./0002-log-format.md) — Log format and event kinds
- [0003](./0003-tool-calls-are-scheme-applications.md) — Model tool calls are Scheme applications
- [0004](./0004-prim-metadata.md) — Primitive metadata
- [0005](./0005-keychain-crypto.md) — Keychain crypto: one encrypted file, with or without a passphrase
- [0006](./0006-unbound-egress-default.md) — Unbound egress defaults to deny
- [0007](./0007-scheme-scope.md) — Scheme scope: the language is Brote, documented first
- [0008](./0008-llm-provider-ollama-first.md) — The model client is a Provider interface: Ollama, OpenAI's two APIs and what copies them, Anthropic
- [0009](./0009-context-and-cache-discipline.md) — Context and cache discipline: a request only adds to the one before it
- [0010](./0010-core-frontend-boundary.md) — Core/front-end boundary
- [0011](./0011-terminal-stack.md) — Terminal stack (retired 2026-12-19, with the terminal client)
- [0012](./0012-two-binaries.md) — Two binaries, always: the installed one is a release or a package
- [0013](./0013-promotion.md) — Promotion (retired 2026-12-19)
- [0014](./0014-init-scm-convention.md) — `.nodwyn/init.scm` convention
- [0015](./0015-friction-log.md) — Friction log (retired 2026-12-19)
- [0016](./0016-fallback-is-allowed.md) — Fallback is allowed and honest
- [0017](./0017-standing-command-approvals.md) — No command or write is approved in advance; what "Don't ask" answers, and which paths always need a person
- [0018](./0018-turn-budgets-and-long-runs.md) — Turn budgets and long-running turns: a task's own limits, the progress guard, and runs that go on while their turns change the files
- [0019](./0019-jev-sees-content-never-secrets.md) — The judge sees content, never secrets: every question is redacted and logged, and `judge.content` says who may ask
- [0020](./0020-jev-egress-primitives-register-check.md) — The judge is asked through egress primitives the guard checks; `register-check` can only tighten the guard
- [0021](./0021-ui-after-v0.md) — The daemon, the protocol and the console: who owns a task, what a connection may do, what the console shows
- [0022](./0022-cowork-workspaces-attachments-mcp.md) — Cowork: workspaces, attachments, MCP servers and documents out
- [0023](./0023-untrusted-mcp-servers.md) — Untrusted MCP servers: remote, contained or boxed; pinned tool lists; undeclared tools ask
- [0024](./0024-oauth2-credentials.md) — OAuth2 credentials: sign-in, refresh, scopes, revocation, and the ChatGPT plan
- [0025](./0025-ingress-redaction.md) — Ingress redaction: everything a model reads is redacted on its way into the log; replies stream in safe pieces
- [0026](./0026-the-loop-is-scheme.md) — The agent loop is a Scheme procedure
- [0027](./0027-models-and-narrowed-contexts.md) — Configured models, narrowed contexts, and the models a task may hand work to
- [0028](./0028-scratch-directory.md) — A scratch directory beside the repository, in the system's temporary directory
- [0029](./0029-optional-tool-parameters.md) — Optional tool parameters
- [0030](./0030-one-app-three-ways-to-reach-it.md) — One app, three ways to reach it: what this computer, an invited device and a device with your passkey may each do
- [0031](./0031-renamed-to-nodwyn.md) — The project is renamed nodwyn
- [0032](./0032-working-habits.md) — The default loop: one loop that says little, who answers decides its prompt and tools, and one table of what was tried and what it showed
- [0033](./0033-go-126-base.md) — Go 1.27 is the base, and go.mod names the exact release
- [0034](./0034-sessions-in-git-worktrees.md) — Sessions in git worktrees: a task's own checkout and branch, landed with `git-land`
- [0035](./0035-chat-is-the-way-to-work.md) — A chat is the way to work, and it asks less: writes go ahead, a stopped turn keeps its plan, messages can queue or steer
- [0036](./0036-agents-md-in-the-system-prompt.md) — A repository's AGENTS.md (or CLAUDE.md) joins every system prompt, with the person's own
- [0037](./0037-validate-before-done.md) — Work on nodwyn is validated before it is called done
- [0038](./0038-several-edits-in-one-call.md) — fs-edit takes several edits to one file in one call
- [0039](./0039-named-archived-deleted-tasks.md) — Tasks are named, archived and deleted, and listed by folder
- [0040](./0040-a-conversations-model-is-a-choice.md) — A conversation's model is a choice
- [0041](./0041-model-providers-and-efforts.md) — Providers, models and efforts are chosen in the console; what an entry leaves unset is what its provider publishes
- [0043](./0043-fs-edit-works-on-the-text-the-model-reads.md) — fs-edit works on the text the model reads, so a line with a credential on it can be edited

- [0045](./0045-project-trust-and-security-boundaries.md) — User-owned project trust, keys over HTTPS only, keychain bounds, and one identity for a project's path
- [0046](./0046-the-judge-is-a-providers.md) — The judge is a provider's (Jev or OpenAI's Decisions API), and a tool: it answers nothing for the person
- [0047](./0047-a-tasks-judge-is-a-choice.md) — A task's judge is a choice beside its model; Settings has five tabs and one rule for saving
- [0048](./0048-experimental-terminal.md) — A terminal for the model, in every session, contained by the work box
- [0049](./0049-scheduled-tasks.md) — Scheduled tasks, one task each, on a rule said in words; a task's limits are its own, none unless set
- [0050](./0050-retrieval.md) — Retrieval: `index-search` over the repository, the conversation and, when allowed, earlier tasks; embeddings not built
- [0051](./0051-task-memory.md) — Task memory: a card for each turn, the compaction notes and the events' words, kept beside the log
- [0052](./0052-the-console-installs-on-a-phone.md) — The console installs on a phone as a web app, and tells a paired browser by Web Push while nodwyn is closed
- [0053](./0053-workflows.md) — Workflows: timetables running a message or a Scheme program, a daily spend limit, a login item and desktop notices
- [0054](./0054-several-hosts-in-one-window.md) — Several hosts in one window: links between nodwyns, with owner access or tasks only, and why a link is trusted less than a passkey
- [0055](./0055-sandbox-mode.md) — Sandbox mode: a run on a disposable machine, unattended and with no box of its own
- [0056](./0056-managed-child-apps.md) — A managed service for children's apps (withdrawn 2026-11-21, never deployed)
- [0057](./0057-read-only-calls-run-together.md) — A batch of read-only calls runs together
- [0058](./0058-apache-licence-and-public-repository.md) — Apache 2.0, and a public repository on GitHub
- [0059](./0059-website-on-github-pages.md) — A website on GitHub Pages, built from the docs: a guide for the console, standalone and server use, and the repository's docs as the reference
- [0060](./0060-windows-through-wsl2.md) — Windows through WSL 2 and a Windows browser; route documented, native port deferred, WSL acceptance gate and integration not built

- [0061](./0061-platform-test-runner.md) — Platform-weighted process sharding, a non-race iteration command, and race acceptance before pushes
- [0062](./0062-the-task-browser.md) — The task's web browser: on the sites listed and, in the box, the project's hosts; an action asks only with the box off
- [0063](./0063-live-model-checks.md) — Live model checks, run by the Gitea runner or `make live`, which can start a release
- [0064](./0064-the-iphone-app.md) — The iPhone app: a client of the console's bridge, built and signed by whoever installs it; no background notices
- [0065](./0065-work-runs-in-boxes.md) — The model's work runs in a box, and only what crosses its edge is asked: a new host waits for the person, and no box means no commands
- [0066](./0066-held-results.md) — A result can be held unread and screened by the judge before the model reads it; experimental, off
- [0067](./0067-the-terminal-ui-is-removed.md) — The full-screen terminal client is removed: line mode is the terminal client and the console the rest
- [0068](./0068-one-current-reference.md) — One current reference (the manual), one page of rules in force, records edited in place, and history kept as history
- [0069](./0069-the-benchmark-is-in-the-repository.md) — The benchmark is in the repository: commits, SWE-bench and everyday tasks, graded by code, compared as two arms
- [0070](./0070-documents-with-nothing-installed.md) — Documents with nothing installed: read, written and shown by nodwyn itself; a scan is a picture or OCR
- [0071](./0071-a-folder-and-its-models-carry-a-label.md) — A folder and its models carry a label, and a request between two that do not match is not sent
