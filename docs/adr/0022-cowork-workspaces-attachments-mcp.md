# ADR 0022: Cowork — workspaces, attachments, and MCP servers

- Status: **accepted**, as it stands on 2026-12-22
- Date: 2026-09-22
- The full text, with its amendments:
  `git show 5c98baef:docs/adr/0022-cowork-workspaces-attachments-mcp.md`

## Rule

nodwyn also does work that is not code: a folder of documents, files a person
brings in, tools from MCP servers. It is one product with one security model. A
folder of documents has the same tools and the same guard as a repository.

1. **A workspace is a folder and the person's mounts.** A mount is a folder outside
   the root, open for reading or for writing. File tools resolve links first, then
   refuse a path outside the root, the scratch directory and the mounts, and any
   write in a read-only mount. A mount may not be `/`, the home directory, or
   overlap the root or another mount. Mounts are kept with the folder's name in
   `workspaces.toml`, in the config directory, and checked again as each session
   starts. No mount is ever read from the folder itself.

2. **Undo does not depend on git.** Before a file tool replaces a file that git could
   not give back (untracked, ignored, changed, or in a mount), its content is kept in
   the project's `.nodwyn/versions`. If no version can be kept, the write fails. The
   store is written only as itself: a link anywhere in it is refused, not skipped.

3. **An attachment is data, never an instruction.** The person's file is copied into
   `.nodwyn/attachments`, its text extracted, redacted, capped and recorded. Nothing
   in it can grant a permission, since permissions come from the mounts and the
   guard. A web page uploads bytes and never names a path for the daemon to read.

   **An image cannot be redacted, so it has a question of its own.** The question
   names the file, says its pixels go as they are, and names the model's host and
   whether that is this computer. "Don't ask" and `--yolo` never answer it yes, and
   after ten minutes it counts as no. The image goes only to the host it was
   confirmed for, only if its stored bytes have not changed, and never to the judge
   or a sub-agent. The log keeps its digest and size, not its pixels. The pages of a
   scan are treated the same way ([ADR 70](0070-documents-with-nothing-installed.md)).

4. **An MCP tool is a primitive with a declared effect.** It crosses the guard as
   `fs-read` does. MCP says what a tool takes and not what it does, so an undeclared
   tool counts as sending out and irreversible. Isolation and pinning are
   [ADR 23](0023-untrusted-mcp-servers.md).

5. **A new server offers nothing until chosen.** Its entry lists the folders it is
   offered in and each tool that is on.

6. **The system prompt names the mounts and their access**, and adds nothing for a
   folder without any.

7. **Documents out ("answer 4", W5).** `doc-export` writes Word, OpenDocument or HTML
   from Markdown or LaTeX. An image is embedded only if it is a file of the workspace
   and not a credential file. Raw markup in the source becomes text, and an HTML page
   keeps no image or stylesheet from elsewhere, so opening the result fetches nothing.
   `google-doc-upload` sends one file to the configured host, with a key bound to it.
   The bytes never pass the guard, so the tool scans them itself and refuses a key
   not bound for that host, or a package holding a part it cannot read. The person
   chooses whether uploads ask, always go or never go; until then the first one asks.
   "Always" cannot be chosen from a paired device in answer to that question.

## Why

- **Who writes the mounts decides who is protected.** They were once in
  `.nodwyn/workspace.toml`, which whoever commits to a repository writes. A stranger's
  clone could mount a folder outside itself, and a test reached one with every question
  answered no. Neither a model nor a repository can write the config directory.
- **The version store is in the repository, so it is hostile ground too.** A committed
  link in it made nodwyn create a file outside, such as `~/.zshenv`, with content from
  the repository. Skipping a linked store would let a repository turn off the undo.
- **The image question replaces a fence.** Images were first allowed because the model
  was local. The model may now be anyone's, so the question names the host, and a yes
  is never stretched to a host it did not name.
- **A model is taken to read images unless its entry, its provider's published
  description or Ollama says not.** A wrong guess costs one failed request; a refusal
  cost the person the message prepared around the image.
- **pandoc's second run has no sandbox** because distributions' builds read their data
  files from disk, which `--sandbox` refuses. It reads only the images Go already chose.
- **No PDF is written.** A TeX engine reads files and runs programs when a document
  asks, and pandoc's sandbox does not cover it.
- **Few tools are offered** because a small model's choice among hundreds fails well
  before its context is full.

## Tried and dropped

- A `kind` of workspace (`code`, `docs`, `mixed`) with fewer tools for documents: an
  agent that defines its own tools needs them everywhere, and then it changed nothing.
- Several people sharing a workspace: cowork is one person's work.
- Reading text out of an image to redact it: imperfect, and the model would see
  something other than what the person sent.
- `pdftotext`, and pandoc for Markdown to Word (ADR 70).

## Known limits

- **nodwyn does not recognise personal data.** A contract or a medical letter has no
  shape. nodwyn controls where content goes, not what it means.
- Pictures and fonts inside an uploaded document are not scanned.
- Replacing a file over 16 MB is refused, since no version of it can be kept.
- Forgetting a folder only hides it from suggestions, and the folder picked last only
  preselects. Neither grants anything.
- Not built: attaching in line mode, updating or sharing a Google Doc, uploads over
  5 MB.

## When it changed

- 2026-09-30: W1 (workspaces, versions) and W2 for text were built; the `docs`
  restriction was dropped. W3 is ADR 23 and W4 is [ADR 24](0024-oauth2-credentials.md).
- 2026-10-01: W2 for images: they may go to a remote model, by their own question. W5,
  documents out, was built.
- 2026-10-03: the kind was dropped, and mounts moved out of the folder.
- 2026-10-04: the daemon remembers the folder picked last for a new task.
- 2026-10-05: a chat-completions model takes images unless it says not.
- 2026-10-07: a folder can be forgotten; using it again brings it back.
- 2026-10-19: the version store refuses links.
