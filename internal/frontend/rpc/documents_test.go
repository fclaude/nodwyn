package rpc

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/pdf"
	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
)

func previewed(t *testing.T, c *client, repo, path string, page int) documentPreview {
	t.Helper()
	var got documentPreview
	if err := json.Unmarshal(c.ok("document.preview", map[string]any{"repo": repo, "path": path, "page": page}), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

// A document of a task's folder is shown as a picture this daemon drew, a
// table, or text, with the folder's own secrets hidden where they are text.
func TestDocumentPreview(t *testing.T) {
	// The first PDF of a process waits for its reader to be compiled, which
	// under the race detector on a busy machine took longer than the client's
	// deadline. The daemon leaves that out of the preview's time too.
	if err := pdf.Ready(t.Context()); err != nil {
		t.Fatal(err)
	}
	socket, _ := start(t, options(t))
	c := connect(t, socket)
	c.hello()
	repo := t.TempDir()
	opened(t, c, repo)
	must.WriteFile(t, filepath.Join(repo, ".env"), []byte("DB_PASSWORD=correct-horse-canary\n"), 0o600)
	must.WriteFile(t, filepath.Join(repo, "report.pdf"), document.PDF(document.Lines("Page one"), document.Lines("Page two"), nil), 0o644)
	must.WriteFile(t, filepath.Join(repo, "letter.docx"), document.Docx("Dear Ada,", "the password is correct-horse-|canary"), 0o644)
	must.WriteFile(t, filepath.Join(repo, "books.xlsx"), document.Xlsx(
		document.Sheet{Name: "Shelf", Rows: [][]string{{"Title", "Year"}, {"<b>Emma</b>", "correct-horse-canary"}}}, document.Sheet{Name: "Empty"}), 0o644)

	got := previewed(t, c, repo, "report.pdf", 0)
	if got.Type != "pdf" || got.Pages != 3 || got.Page != 1 || got.About != "PDF, 3 pages" || got.Text != "" {
		t.Fatalf("%+v", got)
	}
	img, err := jpeg.Decode(bytes.NewReader(got.JPEG))
	if err != nil || img.Bounds().Dx() != got.Width || img.Bounds().Dy() != got.Height || got.Height != pageSides[0] {
		t.Fatalf("the picture: %v, %dx%d", err, got.Width, got.Height)
	}
	if second := previewed(t, c, repo, filepath.Join(repo, "report.pdf"), 2); second.Page != 2 || bytes.Equal(second.JPEG, got.JPEG) {
		t.Fatal("page 2 is page 1")
	}
	if r := c.call("document.preview", map[string]any{"repo": repo, "path": "report.pdf", "page": 4}); r.Error == nil || !strings.Contains(r.Error.Message, "3 pages") {
		t.Fatalf("a page past the end: %+v", r.Error)
	}

	got = previewed(t, c, repo, "letter.docx", 0)
	if !strings.HasPrefix(got.Text, "Dear Ada,\n") || strings.Contains(got.Text, "canary") || got.Cut {
		t.Fatalf("%+v", got)
	}
	got = previewed(t, c, repo, "books.xlsx", 0)
	if len(got.Sheets) != 2 || got.Sheets[0].Name != "Shelf" || got.Sheets[0].Rows[1].Number != 2 || got.Sheets[0].Rows[1].Cells[0] != "<b>Emma</b>" ||
		strings.Contains(got.Sheets[0].Rows[1].Cells[1], "canary") || got.Sheets[1].Rows == nil || got.About != "spreadsheet, 2 sheets" {
		t.Fatalf("%+v", got)
	}
}

// A preview reaches what a task in the folder may read and no more.
func TestDocumentPreviewStaysInTheFolder(t *testing.T) {
	socket, _ := start(t, options(t))
	c := connect(t, socket)
	c.hello()
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	must.MkdirAll(t, filepath.Join(repo, "sub"), 0o755)
	opened(t, c, repo)
	secret := document.Docx("outside")
	must.WriteFile(t, filepath.Join(base, "outside.docx"), secret, 0o644)
	must.WriteFile(t, filepath.Join(repo, "credentials.docx"), secret, 0o644)
	must.WriteFile(t, filepath.Join(repo, ".env"), []byte("TOKEN=canary-token\n"), 0o600)
	must.WriteFile(t, filepath.Join(repo, "notes.txt"), []byte("plain"), 0o644)
	must.WriteFile(t, filepath.Join(repo, "fake.docx"), []byte("plain"), 0o644)
	must.Symlink(t, filepath.Join(base, "outside.docx"), filepath.Join(repo, "link.docx"))
	must.Symlink(t, base, filepath.Join(repo, "up"))
	must.Symlink(t, filepath.Join(repo, ".env"), filepath.Join(repo, "env.docx"))
	for _, tc := range []struct{ repo, path, want string }{
		{repo, "../outside.docx", "inside the task's folder"},
		{repo, filepath.Join(base, "outside.docx"), "inside the task's folder"},
		{repo, "link.docx", "inside the task's folder"},
		{repo, "up/outside.docx", "inside the task's folder"},
		{repo, "credentials.docx", "denylist"},
		{repo, "env.docx", "denylist"},
		{repo, ".env", "denylist"},
		{repo, "notes.txt", "is not a PDF"},
		{repo, "fake.docx", "is not a PDF"},
		{repo, "sub", "is not a file"},
		{repo, "", "inside the task's folder"},
		{base, "outside.docx", "a folder nodwyn works in"},
		{"repo", "a.docx", "a folder nodwyn works in"},
	} {
		if r := c.call("document.preview", map[string]any{"repo": tc.repo, "path": tc.path}); r.Error == nil || !strings.Contains(r.Error.Message, tc.want) {
			t.Errorf("%s in %s: want %q, got %+v", tc.path, tc.repo, tc.want, r.Error)
		}
	}
}

// A reference document lives in a folder mounted beside the task's: it is
// shown by its own path, and a file of a folder that is not mounted is not.
func TestDocumentPreviewReadsAMountedFolder(t *testing.T) {
	socket, _ := start(t, options(t))
	c := connect(t, socket)
	c.hello()
	repo, mounted, other := t.TempDir(), t.TempDir(), t.TempDir()
	c.ok("workspace.save", map[string]any{"path": repo, "name": "proj", "mounts": []any{map[string]any{"path": mounted, "access": "read"}}})
	for _, dir := range []string{mounted, other} {
		must.WriteFile(t, filepath.Join(dir, "terms.docx"), document.Docx("The terms"), 0o644)
	}
	if got := previewed(t, c, repo, filepath.Join(mounted, "terms.docx"), 0); got.Text != "The terms\n" {
		t.Fatalf("%+v", got)
	}
	if r := c.call("document.preview", map[string]any{"repo": repo, "path": filepath.Join(other, "terms.docx")}); r.Error == nil {
		t.Fatal("a folder that is not mounted was read")
	}
}
