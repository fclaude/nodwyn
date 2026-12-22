package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fclaude/nodwyn/internal/extract"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/pdf"
	"github.com/fclaude/nodwyn/test/fakes/document"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// Scans as attachments (ADR 70 §4): a PDF of pictures goes to a model that
// takes images as its pages, through the confirm an image has.

func scanFile(t *testing.T, pages int) string {
	t.Helper()
	// The first PDF compiles its reader, which took six seconds beside the
	// rest of this package's tests and ten once: not the attachment's time,
	// which attachAnswering bounds.
	if err := pdf.Ready(context.Background()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "scan.pdf")
	must.WriteFile(t, path, document.PDF(make([][]document.Text, pages)...), 0o600)
	return path
}

func TestAScanIsAttachedAsItsPagesAfterOneConfirm(t *testing.T) {
	t.Parallel()
	r := imageRig(t, true, nil, fake.Turn{Content: "Checks."})
	receipt, asked, err := r.attachAnswering(scanFile(t, 12), "scan.pdf", "y")
	if err != nil {
		t.Fatal(err)
	}
	if asked == nil || !asked.Prompt.Security || asked.Prompt.Prim != "attach image" || asked.Prompt.Args != "scan.pdf, pages 1 to 10 of 12" {
		t.Fatalf("confirm: %+v", asked)
	}
	host := strings.TrimPrefix(r.srv.URL, "http://")
	reasons := strings.Join(asked.Prompt.Reasons, "\n")
	for _, want := range []string{"scan.pdf is a scan", "its first 10 pages of 12", "cannot be redacted", "fake-vision at " + host + ", on this machine"} {
		if !strings.Contains(reasons, want) {
			t.Errorf("the confirm does not say %q:\n%s", want, reasons)
		}
	}
	records := r.attachRecords()
	if len(records) != 11 || receipt.Type != "pdf" || receipt.Pages != 12 || records[0].Type != "pdf" || !strings.Contains(records[0].Text, "pages 1 to 10 follow as images; the others are not shown") {
		t.Fatalf("%d records, receipt %+v, first %+v", len(records), receipt, records[0])
	}
	for i, p := range records[1:] {
		if p.Type != "image" || p.MediaType != "image/jpeg" || p.Height != scanPageSide || p.Destination != host || p.ApprovedBy != "unix:answerer" || p.Tokens == 0 {
			t.Fatalf("page %d: %+v", i+1, p)
		}
		if _, err := os.Stat(filepath.Join(r.repo, p.Stored)); err != nil {
			t.Fatal(err)
		}
	}
	if e := r.turn("what is on it?"); e != "" {
		t.Fatal(e)
	}
	if n := countImages(t, r.srv.Requests[0]); n != 10 {
		t.Fatalf("the request carries %d images", n)
	}
	if !strings.Contains(string(r.srv.Requests[0].Raw), `Attached image \"scan.pdf, page 10\" (JPEG, `) {
		t.Fatal("a page is not named in the request")
	}
	if replayAll(t, r.logb) != 1 {
		t.Fatal("the request does not replay")
	}
}

// Without a yes no page is kept, recorded or sent, whoever would have
// answered.
func TestAScanIsNotAttachedWithoutAYes(t *testing.T) {
	t.Parallel()
	for name, adjust := range map[string]func(*Options){
		"declined": nil,
		"yolo":     func(o *Options) { o.AutoApprove = true },
	} {
		r := imageRig(t, true, adjust)
		_, _, err := r.attachAnswering(scanFile(t, 1), "scan.pdf", "n")
		if err == nil || !strings.Contains(err.Error(), "declined") {
			t.Fatalf("%s: %v", name, err)
		}
		if stored, _ := filepath.Glob(filepath.Join(r.repo, ".nodwyn", "attachments", "*", "*")); len(r.attachRecords()) != 0 || len(stored) != 0 {
			t.Fatalf("%s: records %+v, kept %v", name, r.attachRecords(), stored)
		}
	}
}

// A model that takes no images gets the text a program here reads of the
// scan, redacted and with nothing to ask; without one, the person is told
// what would do.
func TestAScanForAModelWithoutImagesIsReadHere(t *testing.T) {
	t.Parallel()
	r := imageRig(t, false, nil)
	r.s.ocr = func() extract.OCR {
		return func(_ context.Context, page []byte) (string, error) {
			if !strings.HasPrefix(string(page), "\xff\xd8\xff") {
				t.Errorf("the page is no JPEG: %q", page[:8])
			}
			return "Invoice 42\nkey sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789\n", nil
		}
	}
	receipt, asked, err := r.attachAnswering(scanFile(t, 2), "scan.pdf", "y")
	if err != nil || asked != nil || receipt.Type != "pdf" {
		t.Fatalf("%+v, asked %v, %v", receipt, asked, err)
	}
	if text := r.attachRecords()[0].Text; !strings.Contains(text, "Invoice 42") || !strings.Contains(text, "read by OCR") || strings.Contains(text, "sk-ant-api03-abc") {
		t.Fatalf("text: %q", text)
	}
	r = imageRig(t, false, nil)
	r.s.ocr = func() extract.OCR { return nil }
	_, asked, err = r.attachAnswering(scanFile(t, 1), "scan.pdf", "y")
	if err == nil || asked != nil || !strings.Contains(err.Error(), "scan.pdf is a scan") || !strings.Contains(err.Error(), "does not take images") || !strings.Contains(err.Error(), "install tesseract") {
		t.Fatalf("asked %v, %v", asked, err)
	}
	if n := len(r.logged()); n == 0 {
		t.Fatal("no log")
	}
	for _, ev := range r.logged() {
		if ev.Kind == log.KindAttach {
			t.Fatal("something was attached")
		}
	}
}
