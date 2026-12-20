package rpc

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/log"
)

// spend.read adds every task's requests up by the hour from the time asked,
// read from the logs, closed tasks included, and takes only a time in the
// last 31 days.
func TestSpendReadAddsTheLogsUpByTheHour(t *testing.T) {
	o := options(t)
	if err := os.MkdirAll(o.Paths.SessionsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(log.SessionPath(o.Paths.SessionsDir, "closed"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	cost := 1.5
	for i, ev := range []struct {
		at   time.Time
		kind log.Kind
		p    any
	}{
		{now.Add(-time.Minute), log.KindSessionStart, log.SessionStart{Repo: t.TempDir()}},
		{now.Add(-time.Minute), log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: &cost}}},
	} {
		raw, err := json.Marshal(ev.p)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(f).Encode(log.Event{Seq: uint64(i + 1), TS: ev.at, Session: "closed", Kind: ev.kind, Payload: raw}); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	path, _ := start(t, o)
	c := connect(t, path)
	c.hello()
	var got core.SpendSince
	into(t, c.ok("spend.read", map[string]any{"since": now.Add(-2 * time.Hour)}), &got)
	if len(got.Hours) != 1 || got.Hours[0].Cost != cost || !got.Hours[0].Start.Equal(now.Add(-time.Minute).Truncate(time.Hour)) {
		t.Fatalf("spend: %+v", got)
	}
	for _, since := range []any{now.Add(time.Hour), now.Add(-32 * 24 * time.Hour), "yesterday", nil} {
		if r := c.call("spend.read", map[string]any{"since": since}); r.Error == nil {
			t.Errorf("since %v was accepted", since)
		}
	}
}
