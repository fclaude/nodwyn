# ADR 0070: Documents are read, written and shown with nothing installed

- Status: **accepted** and built, as it stands on 2026-12-22
- Date: 2026-12-21
- The full text: `git show 5c98baef:docs/adr/0070-documents-with-nothing-installed.md`

## Rule

### 1. A PDF is read by PDFium, as WebAssembly, inside the binary

It needs no cgo, no program and no library of the system. **The sandbox is what holds,
not the parser:** the module is given the document's bytes and no file, network or
environment. Each document has a fresh copy, at most 512 MB and 30 seconds, and two are
open at once over all sessions. go-pdfium mounts the whole disk unless told otherwise,
and is told.

A bound is said, not hidden. A document past 2,000 pages or 8 MB of text is read up to
there, and its text says what is missing.

### 2. The model reads documents with `fs-read`

A `.pdf`, `.docx`, `.xlsx` or `.pptx` comes back as text, paged as a text file is. There
is no tool of its own: it would cost every request its description, and a second way to
open a file is a second place for a check to be missing. The denylist, the folder and the
mounts are checked before anything opens the file, and its text is redacted and tainted
as any file's is. Word cuts a line into runs where it was edited, and they are joined
before redaction, so a key cut in two is still a key.

A file is a document when its name and its first bytes both say so.

`index-grep`, repository `index-search` and `index-update` search a named document
through the same guarded `fs-read`. A folder search skips documents unless asked
for `"text"` (embedded text) or `"ocr"` (also scans with local tesseract). Converting
every file on an ordinary code search can take minutes, while excluding even a named
file hid matches in contracts. A call attempts at most 20 new conversions. The
repository index also reads up to 20 ranked snippets again under the guard, with
30 seconds for those reads. Search omits the descriptive header above line one.
Line numbers belong to the extracted text in the chosen mode. A skip, failed
conversion or limit is reported.

`fs-edit` and `fs-write` refuse to write text over a document, or under a document's
name: what the model read is not the file's bytes. The refusal says to write Markdown
and export it.

### 3. A Word document is written in Go

`doc-export` writes Markdown to `.docx` itself, whether or not pandoc is there, so a
document is the same on every computer. pandoc still does `.odt`, `.html` and anything
from LaTeX, where it is installed.

What a source can put in the document is text, pictures of the workspace, and links to
web pages, mail addresses and the document's own headings. There is no field, macro,
template or outside picture, so opening it fetches nothing. A link to a file or a
network share is written as text, since Windows signs in to a share. A picture is PNG,
JPEG or GIF by its content; an SVG can name things to fetch, so it is left out and said.

A source is at most 1 MB: the Markdown parser cannot be stopped, and the worst source
found takes 9 seconds at that size and grows with its square.

### 4. A scan goes to the model the person agrees to, or is read here

- **Attached**, its first ten pages go to the control model as images, if that model takes
  them, after the one question an image has (ADR 22). `--yolo` never answers it. A model
  that takes no images gets the text `tesseract` reads, with nothing asked.
- **In the folder**, it is read by `tesseract` if the person installed it, and its pages
  never leave as pictures. The program gets a picture nodwyn drew and no file of the
  document's, runs in the work box when that is on, and reads at most 50 pages in three
  minutes. The answer says it is OCR and may be wrong.

### 5. The console shows pictures and strings, never the file

`document.preview` draws a PDF's page, reads a spreadsheet as a table, and gives the rest
as text. No address serves the file, so a document cannot be active content in the page
that answers approvals. Whoever may read the task may call it, an invited phone included.

It shows what a task in that folder may read and no more: the folder and its mounts, links
resolved, never a credential file. The client names the path. The list of what a task
touched is what the page offers, and the folder is what the daemon enforces.

## Why

Work that is not code, a contract or a year's receipts, is what a person least wants to
send anywhere. Reading a PDF needed `pdftotext`, writing a Word file needed pandoc, a
scan was refused, and the model could not read a document in its own folder. A document
is also the most hostile input nodwyn takes: a stranger's file, in a format whose parsers
have a long history of faults.

What PDFium costs, measured on 2026-12-21: 9.6 MB more of a stripped binary, nothing at
start, about half a second at the first PDF, and 10 seconds for 1,234 pages where
`pdftotext` takes 2.7. Its licences are compatible, and `nodwyn licenses` prints them.

## Tried and dropped

These were considered and not built.

- **A PDF parser in Go:** those there are lose text on real files, and none draws a page.
- **PDFium through cgo:** twice as fast, with a C++ parser of hostile files in the process
  that holds the keychain.
- **Carrying `pdftotext`:** it is GPL, and a program to build and sign for each platform.
- **Carrying `tesseract` as WebAssembly:** not tried; 4 MB of data for English alone.
- **Showing the model a page of the folder as a picture:** pixels cannot be redacted, and
  the person can attach the file.
- **The browser's own PDF viewer:** a stranger's active content where approvals are
  answered.

## Known limits

- A key that OCR misreads by a letter is not always caught, and a picture of a page shown
  in the console is not redacted.
- The line numbers after a scanned page in a mixed PDF can change if OCR is turned on.
- A spreadsheet's formula is never worked out or shown: its last saved value is.
- The written `.docx` has been checked by nodwyn's reader, macOS's and pandoc's. It has not
  been opened in Word or LibreOffice.
- **Not built:** a Word file drawn as Word lays it out, search inside a shown document, and
  documents in the iPhone app.
