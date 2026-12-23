package rpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/detect/l1"
	"github.com/fclaude/nodwyn/internal/extract"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/pdf"
	"github.com/fclaude/nodwyn/internal/redact"
)

// document.preview (ADR 70 §5) shows a person a document of a task's folder:
// a PDF's page as a picture, a spreadsheet's rows, any other's text. The
// client is given a picture this daemon drew and strings, never the file, so
// nothing the document holds can run, load or link anywhere in the client.

const (
	// previewTime bounds one: it holds up the connection that asked.
	previewTime = 10 * time.Second
	// maxPagePicture and maxPreviewText keep an answer within one frame, a
	// picture being a third longer as base64.
	maxPagePicture = 640 << 10
	maxPreviewText = 256 << 10
)

// pageSides are the sizes a page is drawn at, the next when the one before
// is too large a picture to send.
var pageSides = []int{1600, 1100, 700}

type documentPreviewParams struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
	Page int    `json:"page,omitempty"` // of a PDF, from 1
}

type documentPreview struct {
	Name  string `json:"name"`
	Type  string `json:"type"`  // pdf | docx | xlsx | pptx
	About string `json:"about"` // "PDF, 12 pages"
	// A PDF's page: which, of how many, and its picture, a JPEG.
	Pages  int    `json:"pages,omitempty"`
	Page   int    `json:"page,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	JPEG   []byte `json:"jpeg,omitempty"`
	// Sheets are a spreadsheet's; Text is any other document's.
	Sheets []extract.Sheet `json:"sheets,omitempty"`
	Text   string          `json:"text,omitempty"`
	// Cut says there is more than is shown.
	Cut bool `json:"cut,omitempty"`
}

func (s *server) documentPreview(req request, _ *peer) (any, *rpcError) {
	var p documentPreviewParams
	if err := params(req.Params, &p, "repo", "path", "page"); err != nil {
		return nil, err
	}
	if p.Page < 0 {
		return nil, failure(-32602, "page counts from 1")
	}
	root, rel, rerr := s.documentPath(p.Repo, p.Path)
	if rerr != nil {
		return nil, rerr
	}
	var out documentPreview
	var err error
	s.slow("", func() { out, err = previewDocument(s.ctx, root, rel, max(1, p.Page)) })
	if err != nil {
		return nil, failure(-32000, strings.TrimPrefix(err.Error(), "extract: "))
	}
	return out, nil
}

// documentPath is where a document of a task's folder is: the folder that
// holds it, the task's or one mounted in its workspace, and its path there.
// Whoever asks gets what a task in that folder may read and no more: the
// folder is one nodwyn works in, the path stays in it, links included, and is
// not on the credential denylist.
func (s *server) documentPath(repo, path string) (string, string, *rpcError) {
	root := config.CanonicalPath(repo)
	project, known := s.projectOf(root)
	if !filepath.IsAbs(repo) || !known {
		return "", "", failure(-32602, "repo must be a folder nodwyn works in")
	}
	folders := []string{root}
	if ws, err := config.LoadWorkspace(config.RegistryFile(s.options.Paths), project); err == nil {
		for _, m := range ws.Mounts {
			folders = append(folders, config.CanonicalPath(m.Path))
		}
	}
	abs := path
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs = config.CanonicalPath(abs)
	deny := guard.DefaultDenylist()
	deny.Root = root
	deny.Dirs = append(deny.Dirs, s.options.Paths.ConfigDir, s.options.Paths.DataDir)
	if reason := deny.Denies(abs); reason != "" {
		return "", "", failure(-32602, reason)
	}
	for _, folder := range folders {
		if within(folder, abs) && within(evalOr(folder), evalOr(abs)) && RootRefusal(s.options.Paths, folder) == "" {
			rel, err := filepath.Rel(folder, abs)
			if err == nil && rel != "." {
				return folder, rel, nil
			}
		}
	}
	return "", "", failure(-32602, "path must be inside the task's folder or one mounted in its workspace")
}

// within reports whether path is in folder.
func within(folder, path string) bool {
	rel, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(rel)
}

// projectOf is the project a folder belongs to, a worktree's being its
// repository, and whether nodwyn works in it.
func (s *server) projectOf(root string) (string, bool) {
	infos, _ := s.store().List()
	for _, i := range infos {
		if config.CanonicalPath(i.Repo) == root {
			return i.Project(), true
		}
	}
	if list, err := config.LoadRegistry(config.RegistryFile(s.options.Paths)); err == nil {
		for _, r := range list {
			if r.Path == root {
				return root, true
			}
		}
	}
	return "", false
}

// previewDocument reads and draws the document rel in root. The folder is opened as a
// root, so a link swapped in after the path was judged leads nowhere else.
func previewDocument(ctx context.Context, root, rel string, page int) (documentPreview, error) {
	folder, err := os.OpenRoot(root)
	if err != nil {
		return documentPreview{}, err
	}
	defer folder.Close()
	file, err := folder.Open(rel)
	if err != nil {
		return documentPreview{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return documentPreview{}, err
	}
	name := filepath.Base(rel)
	if !info.Mode().IsRegular() {
		return documentPreview{}, fmt.Errorf("%s is not a file", name)
	}
	raw, err := io.ReadAll(io.LimitReader(file, extract.MaxInput+1))
	if err != nil {
		return documentPreview{}, err
	}
	if len(raw) > extract.MaxInput {
		return documentPreview{}, fmt.Errorf("%s is larger than %d MB, the most that is shown", name, extract.MaxInput>>20)
	}
	if real, err := filepath.EvalSymlinks(filepath.Join(root, rel)); err == nil {
		name = filepath.Base(real) // what a link is called says nothing of its type
	}
	if !extract.StartsAs(raw, name) {
		return documentPreview{}, fmt.Errorf("%s is not a PDF, .docx, .xlsx or .pptx", name)
	}
	if strings.EqualFold(filepath.Ext(name), ".pdf") {
		if err := pdf.Ready(ctx); err != nil {
			return documentPreview{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, previewTime)
	defer cancel()
	out := documentPreview{Name: filepath.Base(rel), Type: strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))}
	if out.Type == "pdf" {
		return previewPage(ctx, raw, page, out)
	}
	// What a person sees here is redacted as the transcript is, which a
	// paired phone shows too. A page's picture cannot be.
	known := l1.New()
	known.Known = guard.DefaultDenylist().FileSecrets(root)
	hide := func(s string) string { return redact.Redact(s, known).Text }
	if out.Type == "xlsx" {
		var about extract.Result
		if out.Sheets, about, out.Cut, err = extract.Sheets(ctx, raw, maxPreviewText, hide); err != nil {
			return documentPreview{}, err
		}
		out.About = about.About()
		return out, nil
	}
	r, err := extract.Bytes(ctx, raw, name)
	if err != nil {
		return documentPreview{}, err
	}
	out.About, out.Text = r.About(), hide(r.Text)
	if len(out.Text) > maxPreviewText {
		out.Text, out.Cut = strings.ToValidUTF8(out.Text[:maxPreviewText], ""), true
	}
	return out, nil
}

func previewPage(ctx context.Context, raw []byte, page int, out documentPreview) (documentPreview, error) {
	for _, side := range pageSides {
		pages, total, err := extract.Pages(ctx, raw, page-1, 1, side)
		if err != nil {
			return documentPreview{}, err
		}
		if len(pages) == 0 {
			return documentPreview{}, fmt.Errorf("%s has %s", out.Name, extract.Count(total, "page"))
		}
		if p := pages[0]; len(p.JPEG) <= maxPagePicture {
			out.About = extract.Result{Type: "pdf", Pages: total}.About()
			out.Pages, out.Page, out.Width, out.Height, out.JPEG = total, page, p.Width, p.Height, p.JPEG
			return out, nil
		}
	}
	return documentPreview{}, errors.New("this page is too large a picture to send")
}
