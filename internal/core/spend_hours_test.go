package core

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/log"
)

// Spend adds every task's model and judge requests up by the hour they were
// answered in, from the hour holding since: priced and unpriced ones, an
// estimate marked as one, a task that answered nothing since left out, and
// a log appended to after a read counted at the next.
func TestSpendAddsEveryTaskUpByTheHour(t *testing.T) {
	t.Parallel()
	st := Store{Dir: t.TempDir()}
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	logs := map[string]*os.File{}
	seqs := map[string]uint64{}
	add := func(id string, offset time.Duration, kind log.Kind, p any) {
		t.Helper()
		f := logs[id]
		if f == nil {
			var err error
			if f, err = os.Create(log.SessionPath(st.Dir, id)); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { f.Close() })
			logs[id] = f
		}
		seqs[id]++
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewEncoder(f).Encode(log.Event{Seq: seqs[id], TS: at.Add(offset), Session: id, Kind: kind, Payload: raw}); err != nil {
			t.Fatal(err)
		}
	}
	price := func(usd float64) *float64 { return &usd }
	for _, id := range []string{"first", "second", "old"} {
		add(id, 0, log.KindSessionStart, log.SessionStart{Repo: t.TempDir()})
	}
	// Last week's task answered nothing in the hours asked for.
	add("old", -30*time.Hour, log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: price(9)}})
	add("first", 10*time.Minute, log.KindUserMsg, log.UserMsg{Text: "work"})
	add("first", 20*time.Minute, log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: price(0.5)}})
	add("first", 70*time.Minute, log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: price(0.25), CostEstimated: true}})
	add("second", 30*time.Minute, log.KindLLMResp, log.LLMResp{})
	add("second", 40*time.Minute, log.KindJevReq, log.JevReq{Usage: &log.JevUsage{InputTokens: 5, Cost: price(0.125)}})
	got, err := st.Spend(at.Add(5 * time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	want := []SpendHour{
		{Start: at, Cost: 0.625, Unpriced: 1, Estimated: true},
		{Start: at.Add(time.Hour), Cost: 0.25, Estimated: true},
	}
	if len(got.Hours) != len(want) || got.Unread != 0 {
		t.Fatalf("hours: %+v", got)
	}
	for i := range want {
		if !got.Hours[i].Start.Equal(want[i].Start) || got.Hours[i].Cost != want[i].Cost || got.Hours[i].Unpriced != want[i].Unpriced || got.Hours[i].Estimated != want[i].Estimated {
			t.Fatalf("hour %d: %+v, want %+v", i, got.Hours[i], want[i])
		}
	}
	// A later hour asked for leaves the earlier ones out; what a log gained
	// since the last read is folded in.
	add("second", 3*time.Hour, log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: price(2)}})
	got, err = st.Spend(at.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Hours) != 2 || got.Hours[0].Cost != 0.25 || got.Hours[1].Cost != 2 || !got.Hours[1].Start.Equal(at.Add(3*time.Hour)) {
		t.Fatalf("after the log grew: %+v", got)
	}
}
