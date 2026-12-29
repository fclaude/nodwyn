package rpc

import (
	"encoding/json"
	"testing"
)

// session.resume answered success whether it opened the stored task or only
// described one another client had open, so a client that resumes without
// checking first could not tell them apart; line mode derived "I opened it"
// from success alone and closed the other client's task when it quit (a
// review, 2026-12-28). The result now says whether this call opened it.
// Decoding into a local struct keeps the test compiling on a daemon without
// the field, where the first assertion must fail.
func TestResumeSaysWhetherItOpenedTheTask(t *testing.T) {
	o := options(t)
	path, stop := start(t, o)
	defer stop()
	c := connect(t, path)
	c.hello()
	var opened sessionDetails
	if err := json.Unmarshal(c.ok("session.open", map[string]any{"repo": t.TempDir()}), &opened); err != nil {
		t.Fatal(err)
	}
	c.ok("session.close", map[string]any{"id": opened.ID})
	var first struct {
		Opened bool `json:"opened"`
	}
	if err := json.Unmarshal(c.ok("session.resume", map[string]any{"id": opened.ID}), &first); err != nil {
		t.Fatal(err)
	}
	if !first.Opened {
		t.Fatal("resume of a stored task did not say it opened it")
	}
	for _, another := range []bool{false, true} {
		client := c
		who := "the same client"
		if another {
			client = connect(t, path)
			client.hello()
			who = "another client"
		}
		var again struct {
			Opened bool `json:"opened"`
		}
		if err := json.Unmarshal(client.ok("session.resume", map[string]any{"id": opened.ID}), &again); err != nil {
			t.Fatal(err)
		}
		if again.Opened {
			t.Fatalf("resume by %s of a task already open said it opened it", who)
		}
	}
}
