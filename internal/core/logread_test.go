package core

import (
	"strings"
	"sync"
	"testing"

	"github.com/fclaude/nodwyn/internal/log"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// A session writes its log after a turn has ended: the task's browser
// records what its proxy let through from the proxy's own goroutine. A test
// reads the log meanwhile, so the rig's log is one that may be read while
// it is written. TestBoxedBrowserReachesTheWorkBoxsServer failed the race
// suite on 2026-12-18 when the rig's log was a bytes.Buffer, once in some
// hundred runs; this test does the same on every run.
func TestTheRigsLogIsReadWhileTheSessionWritesIt(t *testing.T) {
	t.Parallel()
	r := newRig(t, true, fake.Turn{Content: "unused"})
	const records = 200
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < records; i++ {
			if _, err := r.s.Record(log.KindBrowserEgress, log.BrowserEgress{Method: "GET", Host: "app.localhost", Port: 80, Allowed: true}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	for i := 0; i < records; i++ {
		_ = r.logb.String()
		r.logged()
	}
	wg.Wait()
	if got := strings.Count(r.logb.String(), `"kind":"browser.egress"`); got != records {
		t.Fatalf("the log holds %d of the %d records", got, records)
	}
}
