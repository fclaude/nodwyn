package workflows

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fakeCaller struct {
	calls  []string
	params []any
	answer map[string]any
}

func (f *fakeCaller) Call(_ context.Context, method string, params, result any) error {
	f.calls = append(f.calls, method)
	f.params = append(f.params, params)
	if raw, ok := f.answer[method]; ok && result != nil {
		b, _ := json.Marshal(raw)
		return json.Unmarshal(b, result)
	}
	return nil
}

func timetableAnswer() map[string]any {
	return map[string]any{"session.list": []map[string]any{
		{"id": "20261018T010101Z-aaaabbbb1111", "title": "Release notes", "archived": false, "schedule": map[string]any{
			"definition": map[string]any{"message": "Draft them.", "paused": false, "day_cost": 3.0, "actor": "x"},
			"sentence":   "Tuesdays and Thursdays at 15:00", "next_words": []string{"Tue 20 Oct 15:00", "Thu 22 Oct 15:00"},
			"today": map[string]any{"day": "2026-10-20", "runs": 1, "cost": 0.31}, "history": []map[string]any{{"what": "Finished (Run now)"}},
		}},
		{"id": "20261018T010101Z-ccccdddd2222", "title": "Archived one", "archived": true, "schedule": map[string]any{"definition": map[string]any{"message": "x"}}},
		{"id": "20261018T010101Z-eeeeffff3333", "title": "No schedule"},
	}}
}

// The timetables (scheduled tasks) are listed as the console's page lists
// them, and acted on by the reference the list shows.
func TestTimetablesAreListedAndActedOn(t *testing.T) {
	c := &fakeCaller{answer: timetableAnswer()}
	l, err := Read(context.Background(), c)
	if err != nil || len(l.Timetables) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	out := l.Workflows()
	for _, want := range []string{"Release notes  [bbbb1111]  a timetable", "Tuesdays and Thursdays at 15:00", "Next: Tue 20 Oct 15:00", "Today: 1 run · $0.310 of $3.00 a day · Last: Finished (Run now)"} {
		if !strings.Contains(out, want) {
			t.Errorf("the list has no %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Archived one") || strings.Contains(out, "No schedule") {
		t.Errorf("a task without a schedule, or an archived one, is listed:\n%s", out)
	}
	if msg, err := l.Act(context.Background(), c, "aaaabbbb1111", "pause"); err != nil || msg != "Release notes: paused." {
		t.Fatalf("%q %v", msg, err)
	}
	if msg, err := l.Act(context.Background(), c, "bbbb1111", "run"); err != nil || msg != "Release notes: a run started." {
		t.Fatalf("%q %v", msg, err)
	}
	if _, err := l.Act(context.Background(), c, "aaaabbbb1111", "check"); err == nil {
		t.Error("a timetable was checked")
	}
	if _, err := l.Act(context.Background(), c, "nothing", "pause"); err == nil || !strings.Contains(err.Error(), "no timetable ends with") {
		t.Errorf("a reference that means nothing: %v", err)
	}
	if _, err := l.Act(context.Background(), c, "", "pause"); err == nil {
		t.Error("an empty reference")
	}
	got := c.params[len(c.params)-2:]
	if got[0].(map[string]any)["paused"] != true || got[1].(map[string]any)["id"] != "20261018T010101Z-aaaabbbb1111" {
		t.Fatalf("%+v", got)
	}
	if strings.Join(c.calls[len(c.calls)-2:], ",") != "schedule.pause,schedule.run" {
		t.Fatal(c.calls)
	}
	if !strings.Contains((Listing{}).Workflows(), "No timetables") {
		t.Error("an empty list is not said")
	}
}
