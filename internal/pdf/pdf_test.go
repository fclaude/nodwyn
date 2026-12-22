package pdf

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/test/fakes/document"
)

func open(t *testing.T, data []byte) *Doc {
	t.Helper()
	d, err := Open(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// Nothing is installed: an empty PATH reads a PDF, page by page.
func TestTextNeedsNoProgram(t *testing.T) {
	t.Setenv("PATH", "")
	if _, err := exec.LookPath("pdftotext"); err == nil {
		t.Fatal("setup: a program is still found")
	}
	d := open(t, document.PDF(document.Lines("Roadmap Q4", "Ship the reader"), document.Lines("Second page")))
	if d.Pages() != 2 {
		t.Fatalf("%d pages", d.Pages())
	}
	first, err := d.Text(0)
	if err != nil || first != "Roadmap Q4\nShip the reader\n" {
		t.Fatalf("%q %v", first, err)
	}
	if second, err := d.Text(1); err != nil || second != "Second page\n" {
		t.Fatalf("%q %v", second, err)
	}
}

// A table's row is one line, with its cells in columns.
func TestTextKeepsATablesColumns(t *testing.T) {
	var page []document.Text
	for i, row := range [][]string{{"Item", "Quantity", "Price"}, {"Paper", "12", "4.50"}, {"Ink", "3", "19.00"}} {
		// Written a column at a time, as some programs do.
		for j, x := range []float64{72, 250, 400} {
			page = append(page, document.Text{X: x, Y: 700 - 18*float64(i), Size: 11, S: row[j]})
		}
	}
	text, err := open(t, document.PDF(page)).Text(0)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 3 || strings.Join(strings.Fields(lines[1]), "|") != "Paper|12|4.50" {
		t.Fatalf("not three rows:\n%s", text)
	}
	if a, b := strings.Index(lines[1], "12"), strings.Index(lines[2], "3"); a != b || strings.Index(lines[0], "Quantity") != a {
		t.Fatalf("the columns do not line up:\n%s", text)
	}
}

// Prose in two columns is read a column at a time, not across both.
func TestTextReadsColumnsOfProseThrough(t *testing.T) {
	var page []document.Text
	for _, x := range []float64{72, 330} {
		side := "left"
		if x > 100 {
			side = "right"
		}
		for i := range 10 {
			page = append(page, document.Text{X: x, Y: 700 - 14*float64(i), Size: 10, S: "the " + side + " column has this as line " + string(rune('a'+i))})
		}
	}
	text, err := open(t, document.PDF(page)).Text(0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "left column has this as line a\nthe left column has this as line b\n") ||
		strings.Index(text, "left column has this as line j") > strings.Index(text, "right column has this as line a") {
		t.Fatalf("the columns are mixed:\n%s", text)
	}
}

// What a person typed into a form is read with it, and drawn.
func TestAFilledInFormIsReadWithItsAnswers(t *testing.T) {
	d := open(t, document.Form("Ada Lovelace"))
	text, err := d.Text(0)
	if err != nil || !strings.Contains(text, "Name:") || !strings.Contains(text, "Ada Lovelace") {
		t.Fatalf("%q %v", text, err)
	}
}

func TestAScanHasNoTextAndIsDrawn(t *testing.T) {
	d := open(t, document.PDF(nil))
	if text, err := d.Text(0); err != nil || strings.TrimSpace(text) != "" {
		t.Fatalf("%q %v", text, err)
	}
	img, err := d.Render(0, 800)
	if err != nil {
		t.Fatal(err)
	}
	got, err := jpeg.Decode(bytes.NewReader(img.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dy() != 800 || b.Dx() != img.Width || img.Height != 800 {
		t.Fatalf("drawn %v, said %dx%d", b, img.Width, img.Height)
	}
	// The picture is there: its middle is not all white paper.
	dark := 0
	for x := 150; x < 500; x++ {
		if r, _, _, _ := got.At(x, 300).RGBA(); r < 0x8000 {
			dark++
		}
	}
	if dark < 50 {
		t.Fatalf("the page is blank where its picture is (%d dark pixels)", dark)
	}
}

func TestWhatDoesNotOpenSaysWhy(t *testing.T) {
	if _, err := Open(context.Background(), document.Locked()); !errors.Is(err, ErrPassword) {
		t.Fatalf("locked: %v", err)
	}
	for _, bad := range []string{"", "not a PDF", "%PDF-1.7\n%%EOF"} {
		if _, err := Open(context.Background(), []byte(bad)); !errors.Is(err, ErrDamaged) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

// A page that would never end is stopped when its time is up, and the next
// document opens.
func TestAnEndlessPageIsStopped(t *testing.T) {
	open(t, document.PDF(document.Lines("the reader is compiled")))
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	d, err := Open(ctx, document.Endless())
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if _, err := d.Text(0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("not stopped: %v", err)
	}
	if took := time.Since(began); took > 10*time.Second {
		t.Fatalf("stopped after %s", took)
	}
	d.Close()
	if text, err := open(t, document.PDF(document.Lines("next"))).Text(0); err != nil || text != "next\n" {
		t.Fatalf("%q %v", text, err)
	}
}

// A page that unpacks to millions of characters is refused by its count, or
// stopped at the module's memory; either way the next one opens.
func TestABombIsBounded(t *testing.T) {
	// The time is only so that the test ends: a slow machine under the race
	// detector took a minute over a page twice this size.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	d, err := Open(ctx, document.Bomb(2<<20))
	if err != nil {
		t.Fatal(err)
	}
	// Closed on a failure too: a document left open keeps one of the two
	// places, and TestDocumentsWaitTheirTurn then waits for it in vain.
	t.Cleanup(d.Close)
	if _, err := d.Text(0); !errors.Is(err, ErrDense) {
		t.Fatalf("300,000 characters: %v", err)
	}
	d.Close()
	if text, err := open(t, document.PDF(document.Lines("next"))).Text(0); err != nil || text != "next\n" {
		t.Fatalf("%q %v", text, err)
	}
}

// More documents than may be open at once wait their turn, and each gets it.
// go-pdfium's own bound can lose a waiter, by its code: one that finds it full
// just before the last document is let go is never woken.
func TestDocumentsWaitTheirTurn(t *testing.T) {
	data := document.PDF(document.Lines("one of many"))
	open(t, data) // the module is compiled, and one place is taken
	for range 300 {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		done := make(chan error, 3)
		for range cap(done) {
			go func() {
				d, err := Open(ctx, data)
				if err == nil {
					d.Close()
				}
				done <- err
			}()
		}
		for range cap(done) {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
		cancel()
	}
}
