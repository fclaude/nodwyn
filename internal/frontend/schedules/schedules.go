// Package schedules is what the command line (nodwyn schedules) takes of
// ADR 53: reading which of the daemon's tasks have a schedule, saying
// them in words, and acting on them by a short reference. The daemon says the
// sentences and statuses; this only lays them out, so the console and the CLI
// tell the same story.
package schedules

import (
	"context"
	"fmt"
	"strings"

	"github.com/fclaude/nodwyn/internal/frontend/plain"
	"github.com/fclaude/nodwyn/internal/frontend/rpc"
)

// Caller is what the daemon connection offers: *rpc.Client.
type Caller interface {
	Call(ctx context.Context, method string, params, result any) error
}

// Ref is the short name a person types for an id: its last eight characters,
// the random part of the ids the daemon makes.
func Ref(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[len(id)-8:]
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Listing is what the console's Schedules page holds: the tasks with a
// schedule that are not archived.
type Listing struct {
	Tasks []rpc.SessionInfo
}

// Read reads a Listing from the daemon.
func Read(ctx context.Context, c Caller) (Listing, error) {
	var l Listing
	var sessions []rpc.SessionInfo
	if err := c.Call(ctx, "session.list", struct{}{}, &sessions); err != nil {
		return l, err
	}
	for _, s := range sessions {
		if s.Schedule != nil && s.Schedule.Definition != nil && !s.Archived {
			l.Tasks = append(l.Tasks, s)
		}
	}
	return l, nil
}

// name is what a schedule is called: its task's title, else its first
// message.
func name(s rpc.SessionInfo) string {
	if s.Title != "" {
		return s.Title
	}
	return s.FirstMessage
}

// String says every schedule, one block each.
func (l Listing) String() string {
	if len(l.Tasks) == 0 {
		return "No schedules. One starts from Home's Schedule dialog or a task's Schedule….\n"
	}
	var b strings.Builder
	for i, s := range l.Tasks {
		if i > 0 {
			b.WriteString("\n")
		}
		sc := s.Schedule
		fmt.Fprintf(&b, "%s  [%s]\n", name(s), Ref(s.ID))
		fmt.Fprintf(&b, "  %s\n", sc.Sentence)
		switch {
		case sc.Definition.Paused:
			b.WriteString("  Paused\n")
		case sc.Held != "":
			fmt.Fprintf(&b, "  %s\n", sc.Held)
		case len(sc.NextWords) > 0:
			fmt.Fprintf(&b, "  Next: %s\n", sc.NextWords[0])
		default:
			b.WriteString("  No automatic time pending\n")
		}
		today := "No run today"
		if sc.Today.Runs > 0 {
			today = fmt.Sprintf("Today: %d run%s · %s", sc.Today.Runs, plural(sc.Today.Runs), plain.USD(sc.Today.Cost, false))
		}
		if sc.Definition.DayCost > 0 {
			today += fmt.Sprintf(" of %s a day", plain.USD(sc.Definition.DayCost, false))
		}
		fmt.Fprintf(&b, "  %s", today)
		if len(sc.History) > 0 {
			fmt.Fprintf(&b, " · Last: %s", sc.History[0].What)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Act pauses, resumes or runs now the schedule a reference names, and says
// what was done.
func (l Listing) Act(ctx context.Context, c Caller, ref, action string) (string, error) {
	var found []rpc.SessionInfo
	for _, s := range l.Tasks {
		if ref != "" && strings.HasSuffix(s.ID, ref) {
			found = append(found, s)
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("no schedule ends with %q: the list shows each one's reference in brackets", ref)
	case 1:
	default:
		return "", fmt.Errorf("%q ends %d schedules: give more of it", ref, len(found))
	}
	s := found[0]
	switch action {
	case "pause", "resume":
		if err := c.Call(ctx, "schedule.pause", map[string]any{"id": s.ID, "paused": action == "pause"}, nil); err != nil {
			return "", err
		}
		return name(s) + ": " + map[string]string{"pause": "paused", "resume": "resumed"}[action] + ".", nil
	case "run":
		if err := c.Call(ctx, "schedule.run", map[string]any{"id": s.ID}, nil); err != nil {
			return "", err
		}
		return name(s) + ": a run started.", nil
	}
	return "", fmt.Errorf("a schedule is paused, resumed or run now, not %q", action)
}
