# ADR 0070: Documents are read, written and shown with nothing installed

- Status: accepted; implemented 2026-12-21, slice by slice as the sections below say
- Date: 2026-12-21
- Amends: ADR 22 (§3, attachments: PDF needs no `pdftotext`; W5: a `.docx`
  from Markdown needs no pandoc)

## Context

nodwyn is to be useful for work that is not code: a contract, a form, a
year's receipts, a letter to write. That work is also the work a person
least wants to send anywhere, so it must be done on their computer, by what
they installed when they installed nodwyn. It was not:

- a PDF was read only where `pdftotext` was installed, which is on no
  person's computer by itself;
- a document was read only when a person attached it. The model could not
  read a Word file or a PDF that was simply in its folder, except by finding
  a program for it with the shell;
- a Word document was written only through pandoc;
- a scan was refused, with a question mark ("a scan?") and no way forward;
- nothing showed a document in the console.

A document is also the most hostile input nodwyn takes: a file somebody
else made, in a format whose parsers have a long history of faults, read
because somebody asked "what does this say".

## Decision

### 1. PDF is read by PDFium, in a WebAssembly sandbox, in the binary

`internal/pdf` runs PDFium compiled to WebAssembly
(`github.com/klippa-app/go-pdfium`, its WebAssembly mode) in wazero, a
WebAssembly runtime in pure Go. No cgo, no program started, no library of
the system; `pdftotext` is no longer called, installed or not.

What was checked before taking the dependency, on 2026-12-21:

| | |
|---|---|
| Licences | go-pdfium MIT, wazero and go-commons-pool Apache 2.0, uuid BSD; PDFium BSD and Apache 2.0, with the permissive libraries inside it. All compatible with Apache 2.0. `NOTICE` names PDFium, and `nodwyn licenses` prints each licence (`licenses/pdfium.txt`, written by hand, since `go list` knows nothing of a module's insides) |
| Build | `CGO_ENABLED=0` for linux and darwin, amd64 and arm64 |
| Size | 9.6 MB more of a stripped binary (17.1 to 26.6 MB on darwin/arm64), 6 MB of it PDFium |
| Start | nothing when no PDF is read: the module is a constant, compiled at the first PDF, once, in 0.4 to 0.5 s |
| Vulnerabilities | `govulncheck` v1.9.0: none found |
| Speed | 1,234 pages in 10 s, where `pdftotext -layout` takes 2.7 s; a page in 8 ms |

It is at least as good as `pdftotext -layout` was on this repository's book
(1,234 pages of prose, code and tables) and the test files: PDFium says
where each character is, and `layout.go` puts them back where they stand, so
a table's row is a line and its columns line up. It does two things more:
prose set in columns is read a column at a time, not across them, and what a
person typed into a form is read with the form.

**The sandbox is what holds, not the parser.** The module is given the
document's bytes and nothing else: no file (go-pdfium mounts the whole disk
unless told otherwise, and is told), no network, no environment. A document
gets a fresh copy of the module, at most 512 MB of memory and 30 seconds, and
at most two are open at once over all sessions. A page of more than 200,000
characters is passed over, since each costs memory outside the sandbox. This
PDFium has no JavaScript in it.

**A bound is said, not hidden.** At most 2,000 pages and 8 MB of text are
read, and a document past a bound is read up to it and its text ends with
which pages are not shown and why. A page with no text says so. Pages are
headed `## Page N`, as slides are, so an answer can say where it read a thing.

### 2. The model reads the documents in its folder

`fs-read` of a `.pdf`, `.docx`, `.xlsx` or `.pptx` returns its text, under a
first line that says what it is (`[PDF, 12 pages, as 431 lines of text]`) and
paged by the `start` and `count` a text file is. There is no new tool: the
request would carry its description in every session, and a second way to open
a file is a second place for the checks to be missing. So a document passes
exactly the checks a read passes, before anything opens it: the credential
denylist, the folder pin (a link is resolved first), the mounts. Its text is
tainted `external:file` and redacted where every tool result is, known
secrets of the folder's `.env` included. Word cuts a line into runs wherever
it was edited; they are joined before the text is redacted, so a key cut in
two is still a key (exfiltration scenarios 032 to 034).

A file is a document when its name and its first bytes both say so: a test's
fixture that is only called `report.pdf` is the text it holds.

`fs-edit` and `fs-write` refuse a document, and `fs-write` refuses a new file
with such a name and text in it: what the model read is not the file's bytes,
and writing it back would leave a file nothing opens. The refusal says to
write Markdown and export it.

The Office readers say more than they did. A Word file's headings are marked,
its lists carry the numbers Word shows and does not store (a contract's
"2.1(b)" was missing), a table's row is a line. A spreadsheet's dates read as
dates, where they read as `46012`. A formula is never worked out and never
shown: the value last saved is. The text of one Office file is bounded at
8 MB and 30 seconds, since a small file can name one long string from
thousands of cells; a part that unpacks to more than it declares is refused.

The text of the last three documents is kept in memory, by a digest of their
bytes, since a long one is read a range at a time.

`index-grep` does not look inside documents.

### 3. A Word document is written in Go

`doc-export` of Markdown to `.docx` is written by `internal/docx`: headings,
paragraphs with bold, italic, struck text, code and links, lists, task lists,
tables, quotes, code, footnotes and pictures, with the front matter's title,
author and date. It is used whether or not pandoc is installed, so a document
is the same on every computer. Markdown is parsed by goldmark
(`github.com/yuin/goldmark`, MIT, pure Go, no dependencies of its own), since
CommonMark's rules are long and a parser written for this would get them
wrong.

pandoc stays for the rest, where it is installed: `.odt`, `.html`, and
anything from LaTeX. HTML was left there though it would be little work: a
model writes a page itself with `fs-write`, and there is no program without
which a person cannot make one.

The checks are the ones an export had. Source and target pass the guard as a
read and a write, the target's previous version is kept, and the pictures go
through `vetImage`: a file of the workspace, not credential-shaped, not behind
a link that is. The writer itself opens no file; it is given the bytes. It
adds one check, that a picture is one by its content, and one restriction:
PNG, JPEG and GIF, which every Word shows. An SVG or a metafile, which pandoc
embedded, is left out and said: both can name things to fetch.

What a source can put in the document is text, and links to web pages, mail
addresses and the document's own headings. A link to a file, a script or a
network share (`\\host\share`, to which Windows signs in) is its text alone.
Markup written into the source is shown as text. The document holds no field,
macro, template or external picture, so opening it fetches nothing.

A source is at most 1 MB and nests at most 100 deep. goldmark cannot be
stopped, and its worst source found (link definitions only) takes 9 s at 1 MB
and grows with the square of it.

Checked by reading it back with `internal/extract`, by a test of the package
(each part well formed and typed, each relationship, style, list, note and
bookmark defined), and by macOS's own reader and pandoc's where they are
installed. It has not been opened in Word or LibreOffice.

### 4. A scan is shown to the model that was agreed to, or read here

A PDF with text on no page is a scan. It is one of two things to a person, and
what happens follows from who chose it:

- **Attached, it goes to the control model as images** of its first ten pages,
  1,600 pixels high (some 1,100 tokens each), if that model takes images. It is
  asked about once, by the confirm an image has: a security confirm that says
  the pixels cannot be redacted, how many pages there are, and the host they go
  to, on this machine or another. `--yolo` never answers it. Each page is then
  an attached image like any other: kept in the attachment store, bound to that
  host, never given to the judge or a sub-agent.
- **In the folder, it is read by `tesseract`**, if the person installed it, and
  never sent as a picture: `fs-read` returns text or an error, and no page
  leaves by it. A picture nodwyn drew goes in on standard input and text comes
  out, with fixed arguments, a minute a page, 50 pages and three minutes in
  all, in the work box (or with the scrubbed environment where the box is off).
  The program sees no file of the document's, and the pages are redacted as
  text (scenario 035). The answer says it was read by OCR and may be wrong.
  Pages without text in a document that has some are read the same way.

An attached scan for a model that takes no images is read by tesseract too,
where it is installed, with nothing asked: its text stays as local as any
file's. Where nothing can read a scan, the refusal says what would.

A redactor knows a key by its shape or its exact value, so one that OCR misread
by a letter is not always caught. That is a limit of reading pictures at all.

### 5. The console shows a document as pictures and strings

A task's side panel lists the documents it read, wrote or was given, and opens
each in the centre, on a phone too: a PDF a page at a time as a picture, a
spreadsheet as a table, a Word file or a presentation as its text.

`document.preview` is a method of the daemon, reached through the bridge as
`versions.diff` is, with the same sign-in and for the same callers, a paired
phone, a read-only console and a linked host included. It is never the file
that is sent, and there is no address that serves one: the daemon draws the
page and reads the rest, so a document has no way to be active content in the
browser. The picture is decoded onto a canvas, so the console's content
security policy, which loads pictures from the console's own files only, needs
no exception; every string is a text node.

It shows what a task in that folder may read and no more: a folder nodwyn works
in or one mounted in its workspace, a path that stays in it with links
resolved, not on the credential denylist, and a file that is a document by its
content. The folder is opened as a root, so a link swapped in between the check
and the read leads nowhere else. The path comes from the client and not from
the log: the list of what a task touched is what the page offers, not what the
daemon enforces, since the folder is what the task was given.

Text and cells are redacted as the transcript is, the folder's own `.env`
values included. A page's picture is not, and goes to a person signed in to
their own console, never to a model.

An answer fits one frame: a page of at most 640 KB, drawn smaller when it would
be larger, a thousand rows, 256 KB of text, and ten seconds.

Not built: a Word file drawn as Word lays it out, search in a document, the
iPhone app.

## Rejected

- **A PDF parser written in Go.** The ones there are read simple files and
  lose text on real ones (fonts with their own encodings, forms, columns),
  and none draws a page, which scans and the preview need.
- **PDFium through cgo.** Twice as fast, and a C++ parser of hostile files
  in the process that holds the keychain.
- **Carrying `pdftotext`.** poppler is GPL, and would be a program per
  platform to build and sign.
- **Carrying tesseract as WebAssembly.** Not tried. It would read a scan with
  nothing installed, at the price of the program and 4 MB of data for English
  alone, with every other language to choose or fetch.
- **A tool that shows the model a page of the folder as a picture.** Pixels
  cannot be redacted, so each would need the confirm; a person who wants it can
  attach the file.
- **Sending the PDF to the browser's own viewer.** It is active content from a
  stranger, in the origin that can answer approvals.
