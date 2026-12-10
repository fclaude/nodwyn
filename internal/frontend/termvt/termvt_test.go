package termvt

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/termemu"
)

// Cell text must be copied while output is excluded: the upstream emulator
// returns pointers into its mutable screen and scrollback buffers.
func TestCellTextWhileOutputChanges(t *testing.T) {
	e, err := termemu.New(8, 2, 4)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Write([]byte("seed\r\nseed\r\n")); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		for i := 0; i < 2000; i++ {
			if _, err := e.Write([]byte("abcdefgh\r\n")); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	close(start)
	for i := 0; i < 2000; i++ {
		e.Cell(0, 0)
		e.HistoryCell(0, 0)
	}
	wg.Wait()
	if text, ok := e.Cell(0, 0); !ok || text != "a" {
		t.Fatalf("screen cell = %q, %v; want a, true", text, ok)
	}
	if text, ok := e.HistoryCell(0, 0); !ok || text != "a" {
		t.Fatalf("history cell = %q, %v; want a, true", text, ok)
	}
}

// The emulator runs outside the work box (ADR 65), so it is part of the
// box's edge: a program in the box may print anything, and the emulator
// must not carry program-chosen bytes anywhere but the screen. OSC 52 (set
// the clipboard), a title set and then asked for (CSI 21 t, which some
// terminals answer with the title, typed back as input) and a
// hyperlink have no effect beyond the screen, and nothing is sent back as
// input but the fixed reports a program may ask for.
func TestProgramOutputReachesOnlyTheScreen(t *testing.T) {
	e, err := termemu.New(40, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	defer e.CloseInput()
	got := make(chan string, 16)
	go func() {
		buf := make([]byte, 256)
		for {
			n, err := e.Read(buf)
			if n > 0 {
				got <- string(buf[:n])
			}
			if err != nil {
				close(got)
				return
			}
		}
	}()
	evil := "\x1b]52;c;cm0gLXJmIH4K\x07" + "\x1b]2;rm -rf ~\r\x07" + "\x1b[21t" + "\x1b]8;;http://x.invalid\x07link\x1b]8;;\x07"
	if _, err := e.Write([]byte(evil + "ok")); err != nil {
		t.Fatal(err)
	}
	// A device-attributes query is answered with the emulator's fixed reply,
	// which shows the read side works.
	if _, err := e.Write([]byte("\x1b[c")); err != nil {
		t.Fatal(err)
	}
	var answers []string
	timeout := time.After(time.Second)
collect:
	for {
		select {
		case s, ok := <-got:
			if !ok {
				break collect
			}
			answers = append(answers, s)
		case <-timeout:
			break collect
		}
	}
	all := strings.Join(answers, "")
	if strings.Contains(all, "rm -rf") || strings.Contains(all, "cm0gLXJmIH4K") || strings.Contains(all, "x.invalid") {
		t.Fatalf("program-chosen bytes came back as input: %q", all)
	}
	if !strings.Contains(all, "\x1b[?") {
		t.Fatalf("the device-attributes query was not answered: %q", all)
	}
}
