// Package workflows is what the command line (nodwyn workflows) takes of
// ADR 53: reading the daemon's timetables, which are scheduled tasks, saying
// them in words, and acting on them by a short reference. The daemon says the
// sentences and statuses; this only lays them out, so the console and the CLI
// tell the same story.
package workflows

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

// Listing is what the console's Workflows page holds: the timetables
// (scheduled tasks) that are not archived.
type Listing struct {
	Timetables []rpc.SessionInfo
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
			l.Timetables = append(l.Timetables, s)
		}
	}
	return l, nil
}

// name is what a timetable is called: its task's title, else its first
// message.
func name(s rpc.SessionInfo) string {
	if s.Title != "" {
		return s.Title
	}
	return s.FirstMessage
}

// Workflows says every timetable, one block each.
func (l Listing) Workflows() string {
	if len(l.Timetables) == 0 {
		return "No timetables. One starts from Home's Schedule dialog or a task's Schedule….\n"
	}
	var b strings.Builder
	for i, s := range l.Timetables {
		if i > 0 {
			b.WriteString("\n")
		}
		sc := s.Schedule
		fmt.Fprintf(&b, "%s  [%s]  a timetable: the runs go into this task\n", name(s), Ref(s.ID))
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

// Act pauses, resumes or runs now the timetable a reference names, and says
// what was done.
func (l Listing) Act(ctx context.Context, c Caller, ref, action string) (string, error) {
	var tables []rpc.SessionInfo
	for _, s := range l.Timetables {
		if ref != "" && strings.HasSuffix(s.ID, ref) {
			tables = append(tables, s)
		}
	}
	switch len(tables) {
	case 0:
		return "", fmt.Errorf("no timetable ends with %q: the list shows each one's reference in brackets", ref)
	case 1:
	default:
		return "", fmt.Errorf("%q ends %d timetables: give more of it", ref, len(tables))
	}
	s := tables[0]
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
	return "", fmt.Errorf("a timetable is paused, resumed or run now, not %q", action)
}
