package core

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/budget"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/event"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/schedule"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

func TestScheduledRunsResetSpendAndResume(t *testing.T) {
	srv := fake.NewT(t, fake.Turn{Content: "first"}, fake.Turn{Content: "second"})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	d := log.SessionSchedule{Definition: schedule.Definition{Message: "check", Repeat: "daily", At: "2026-10-16T09:00", Cost: 2}}
	if _, err = s.Record(log.KindSessionSchedule, d); err != nil {
		t.Fatal(err)
	}
	cost := 1.5
	if _, err = s.Record(log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: &cost}}); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 2; n++ {
		if err = s.SendScheduled("check", log.ScheduleRun{Due: time.Now(), Started: time.Now(), Cost: 2, Manual: true}); err != nil {
			t.Fatal(err)
		}
		followBudget(t, s, func(event.Checkpoint) { t.Fatal("earlier run's spend carried over") })
		got, ok := s.RunSpend()
		if !ok || got != 0 {
			t.Fatalf("run spend %v %v", got, ok)
		}
		if _, err = s.Record(log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: &cost}}); err != nil {
			t.Fatal(err)
		}
		id := s.ID()
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
		s, err = Resume(o, id)
		if err != nil {
			t.Fatal(err)
		}
		got, ok = s.RunSpend()
		if !ok || math.Abs(got-1.5) > 1e-8 {
			t.Fatalf("resumed spend %v %v", got, ok)
		}
	}
	defer s.Close()
	state, err := (Store{Dir: o.Paths.SessionsDir}).Schedule(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	if state.Definition == nil || state.LastRun == nil || !state.Cursor.IsZero() {
		t.Fatalf("%+v", state)
	}
	totals, err := (Store{Dir: o.Paths.SessionsDir}).Totals(s.ID())
	if err != nil {
		t.Fatal(err)
	}
	if totals.Runs != 2 {
		t.Fatalf("run boundaries: %d", totals.Runs)
	}
}

func TestScheduledHandoverWaitsForNextRun(t *testing.T) {
	srv := fake.NewT(t, fake.Turn{Content: "first answer"}, fake.Turn{Content: "Carry the release number 42."}, fake.Turn{Content: "human answer"}, fake.Turn{Content: "next run answer"})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	def := log.SessionSchedule{Definition: schedule.Definition{Message: "check release", Repeat: "daily", At: "2026-10-16T09:00"}}
	if _, err = s.Record(log.KindSessionSchedule, def); err != nil {
		t.Fatal(err)
	}
	bulk := "Earlier release evidence " + strings.Repeat("z", 50000)
	if _, err = s.Record(log.KindUserMsg, log.UserMsg{Text: bulk}); err != nil {
		t.Fatal(err)
	}
	if err = s.SendScheduled(def.Message, log.ScheduleRun{Manual: true}); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	note := s.handover.Load()
	if note == nil || !strings.Contains(note.Text, "42") {
		t.Fatalf("handover: %+v", note)
	}
	for _, ev := range s.EventsSoFar() {
		if ev.Kind == log.KindContextNarrow {
			t.Fatal("handover applied before next run")
		}
	}
	// The note is for the next run: the agent's last answer is still its own.
	if reply, ok := s.FinalReply(); !ok || reply.Content != "first answer" {
		t.Fatalf("the last answer after the handover: %q", reply.Content)
	}
	if err = s.Send("What was that evidence?"); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	if err = s.SendScheduled(def.Message, log.ScheduleRun{Manual: true}); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	// Reading the fake's requests is safe after the final idle event.
	if len(srv.Requests) != 4 {
		t.Fatalf("%d requests", len(srv.Requests))
	}
	if !strings.Contains(string(srv.Requests[2].Raw), "Earlier release evidence") {
		t.Fatal("human follow-up lost the whole conversation")
	}
	// The ask for the note and the note stay out of the conversation.
	if follow := string(srv.Requests[2].Raw); strings.Contains(follow, "Carry the release number 42") || strings.Contains(follow, "handover note") {
		t.Fatal("the human follow-up carries the handover's exchange")
	}
	// The follow-up is in no note, so the next run keeps the whole
	// conversation instead of narrowing to a note that lacks it.
	last := string(srv.Requests[3].Raw)
	if !strings.Contains(last, "Earlier release evidence") || !strings.Contains(last, "What was that evidence?") {
		t.Fatal("next run dropped the follow-up that no note covers")
	}
}

// A scheduled task whose context is large has a handover to prepare after a
// conversation; an evaluation, which has none, ends without a model request
// (P2-039). The fake has no turn to give, so a request fails the test.
func TestAnEvaluationOnAScheduledTaskPreparesNoHandover(t *testing.T) {
	srv := fake.NewT(t)
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	def := log.SessionSchedule{Definition: schedule.Definition{Message: "check release", Repeat: "daily", At: "2026-10-16T09:00"}}
	if _, err = s.Record(log.KindSessionSchedule, def); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Record(log.KindUserMsg, log.UserMsg{Text: "Earlier release evidence " + strings.Repeat("z", 50000)}); err != nil {
		t.Fatal(err)
	}
	if err = s.StartEval("(+ 1 2)", "test"); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	if len(srv.Requests) != 0 || s.handover.Load() != nil {
		t.Fatalf("the evaluation asked the model: %d requests, handover %+v", len(srv.Requests), s.handover.Load())
	}
}

// A Scheme schedule never applies a message handover, so a person's chat
// follow-up must not spend another model request preparing one for it.
func TestASchemeSchedulePreparesNoMessageHandover(t *testing.T) {
	srv := fake.NewT(t, fake.Turn{Content: "The person's answer."})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var def log.SessionSchedule
	if err := json.Unmarshal([]byte(`{"program":"(+ 20 22)","repeat":"daily","at":"2099-11-11T09:00"}`), &def); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(log.KindSessionSchedule, def); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Record(log.KindUserMsg, log.UserMsg{Text: "Earlier context " + strings.Repeat("z", 50000)}); err != nil {
		t.Fatal(err)
	}
	if err := s.Send("Summarise that."); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	if len(srv.Requests) != 1 || s.handover.Load() != nil {
		t.Fatalf("a program's schedule prepared an unused handover: %d requests, handover %+v", len(srv.Requests), s.handover.Load())
	}
}

// A run that follows a note is in no note and, until a later one covers it,
// the next run must still see it: narrowing to the old note dropped small
// runs from the model's memory for good (P2-050). The first run after the
// note does start from it, as nothing was written after the note.
func TestScheduledSmallRunsSurviveTheNextRun(t *testing.T) {
	srv := fake.NewT(t, fake.Turn{Content: "first answer"}, fake.Turn{Content: "Carry the release number 42."}, fake.Turn{Content: "yesterday found gadget 7"}, fake.Turn{Content: "third answer"})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	def := log.SessionSchedule{Definition: schedule.Definition{Message: "check release", Repeat: "daily", At: "2026-10-16T09:00"}}
	if _, err = s.Record(log.KindSessionSchedule, def); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Record(log.KindUserMsg, log.UserMsg{Text: "Earlier release evidence " + strings.Repeat("z", 50000)}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err = s.SendScheduled(def.Message, log.ScheduleRun{Manual: true}); err != nil {
			t.Fatal(err)
		}
		followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	}
	if len(srv.Requests) != 4 {
		t.Fatalf("%d requests", len(srv.Requests))
	}
	if second := string(srv.Requests[2].Raw); strings.Contains(second, "Earlier release evidence") || !strings.Contains(second, "Carry the release number 42") {
		t.Fatal("the run after the note did not start from it")
	}
	if third := string(srv.Requests[3].Raw); !strings.Contains(third, "yesterday found gadget 7") {
		t.Fatal("the third run lost what the second found")
	}
}

func TestScheduledRunDiscardsDontAskAndRequiresApproval(t *testing.T) {
	srv := fake.NewT(t, fake.Turn{ToolCalls: []fake.ToolCall{{ID: "write", Name: "fs-write", Args: map[string]any{"path": "scheduled.txt", "content": "scheduled"}}}}, fake.Turn{Content: "written"})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Config.Approval.DontAsk = true
	o.Config.Approval.Writes = config.ApproveAsk
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = s.SetApproveAll(true, "test"); err != nil {
		t.Fatal(err)
	}
	if err = s.SendScheduled("write", log.ScheduleRun{Manual: true}); err != nil {
		t.Fatal(err)
	}
	events := followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	confirms := 0
	for _, ev := range events {
		if ev.Kind == event.PromptConfirm {
			confirms++
		}
	}
	if confirms != 1 {
		t.Fatalf("scheduled write asked %d times", confirms)
	}
	all, _ := s.ApproveAll()
	if all {
		t.Fatal("scheduled run retained Don't ask")
	}
}

// A scheduled run starts from where its base is now (ADR 49 §3). Close
// removes a worktree that holds nothing, but one a run left ignored files
// in stays, and every later run worked on the first run's base. A worktree
// with no work in it is brought up to its base, its ignored files kept.
func TestScheduledRunStartsFromTodaysBase(t *testing.T) {
	repo, git := gitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("__pycache__/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "add", ".gitignore")
	git(repo, "commit", "-q", "-m", "ignore caches")
	o := worktreeOptions(t, repo, fake.Turn{Content: "run answer"})
	o.NoConfirm = false
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w := s.Worktree()
	if err := os.MkdirAll(filepath.Join(w.Path, "__pycache__"), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(w.Path, "__pycache__", "x.pyc")
	if err := os.WriteFile(cache, []byte("cache"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "today.txt"), []byte("today\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(repo, "add", "today.txt")
	git(repo, "commit", "-q", "-m", "today")
	def := log.SessionSchedule{Definition: schedule.Definition{Message: "run the tests", Repeat: "daily", At: "2026-10-16T09:00"}}
	if _, err = s.Record(log.KindSessionSchedule, def); err != nil {
		t.Fatal(err)
	}
	if err = s.SendScheduled(def.Message, log.ScheduleRun{Manual: true}); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	if got, want := git(w.Path, "rev-parse", "HEAD"), git(repo, "rev-parse", "main"); got != want {
		t.Fatalf("the run started at %s, not at main's %s", got, want)
	}
	if _, err := os.Stat(cache); err != nil {
		t.Fatalf("the ignored file went: %v", err)
	}
}

// A task's schedule is answered from memory while its log is unchanged, as
// its listing is: reading it decoded the task's whole index every time, which
// a list of a few hundred tasks paid for under the daemon's lock (P2-074).
func TestScheduleIsReadOnceWhileTheLogIsUnchanged(t *testing.T) {
	o := diskOptions(t)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	d := log.SessionSchedule{Definition: schedule.Definition{Message: "check", Repeat: "daily", At: "2026-10-16T09:00"}}
	if _, err = s.Record(log.KindSessionSchedule, d); err != nil {
		t.Fatal(err)
	}
	id := s.ID()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	store := Store{Dir: o.Paths.SessionsDir}
	first, err := store.Schedule(id)
	if err != nil || first.Definition == nil {
		t.Fatalf("%+v %v", first, err)
	}
	// The index is what a read would decode: without it, only memory can answer.
	if err := os.Remove(indexPath(o.Paths.SessionsDir, id)); err != nil {
		t.Fatal(err)
	}
	second, err := store.Schedule(id)
	if err != nil || second.Definition == nil || second.Sequence != first.Sequence {
		t.Fatalf("a second read: %+v %v", second, err)
	}
	if _, err := os.Stat(indexPath(o.Paths.SessionsDir, id)); err == nil {
		t.Fatal("the index was decoded and written again for a log that had not changed")
	}
	// A reader's change to what it was given does not reach the next one.
	second.Definition.Message = "changed"
	if third, _ := store.Schedule(id); third.Definition.Message != "check" {
		t.Fatalf("a reader changed the cached schedule: %q", third.Definition.Message)
	}
}

// A schedule's history says what each recent time came to: a run's outcome
// and what it cost, its follow-ups included, or why a time was skipped. It
// is folded into the index, and a rebuilt index says the same as one
// extended event by event.
func TestScheduleHistorySaysWhatEachTimeCameTo(t *testing.T) {
	srv := fake.NewT(t, fake.Turn{Content: "first run"}, fake.Turn{Content: "second run"})
	defer srv.Close()
	o := diskOptions(t)
	o.NoConfirm = false
	o.Provider = llm.NewOllama(srv.URL)
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	d := log.SessionSchedule{Definition: schedule.Definition{Message: "check", Rule: &schedule.Rule{Every: 30, From: "2026-10-19T00:00"}}}
	if _, err = s.Record(log.KindSessionSchedule, d); err != nil {
		t.Fatal(err)
	}
	cost := func(c float64) {
		t.Helper()
		if _, err := s.Record(log.KindLLMResp, log.LLMResp{Usage: log.Usage{Cost: &c}}); err != nil {
			t.Fatal(err)
		}
	}
	store := Store{Dir: o.Paths.SessionsDir}
	// Spend before any run is the task's, not a run's.
	cost(4)
	due := time.Date(2026, 10, 19, 9, 0, 0, 0, time.UTC)
	if err = s.SendScheduled("check", log.ScheduleRun{Due: due, Through: due.Add(time.Hour), Started: due.Add(time.Hour), Missed: 2}); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) {})
	cost(1.5)
	if _, err = s.Record(log.KindScheduleSkip, log.ScheduleSkip{Due: due.Add(90 * time.Minute), Through: due.Add(90 * time.Minute), Started: due.Add(90 * time.Minute), Reason: "task is waiting for an answer"}); err != nil {
		t.Fatal(err)
	}
	// A follow-up after the skip still belongs to the run before it.
	cost(0.5)
	if err = s.SendScheduled("check", log.ScheduleRun{Due: due.Add(2 * time.Hour), Started: due.Add(2 * time.Hour), Manual: true}); err != nil {
		t.Fatal(err)
	}
	followBudget(t, s, func(event.Checkpoint) {})
	cost(0.25)
	id := s.ID()
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	want := []ScheduleEntry{
		{Due: due, Started: due.Add(time.Hour), Missed: 2, Outcome: "completed", Cost: 2},
		{Due: due.Add(90 * time.Minute), Started: due.Add(90 * time.Minute), Skipped: "task is waiting for an answer"},
		{Due: due.Add(2 * time.Hour), Started: due.Add(2 * time.Hour), Manual: true, Outcome: "completed", Cost: 0.25},
	}
	check := func(state ScheduleInfo) {
		t.Helper()
		if len(state.History) != len(want) {
			t.Fatalf("history %+v", state.History)
		}
		for i, e := range state.History {
			e.Seq = 0
			if !e.Due.Equal(want[i].Due) || !e.Started.Equal(want[i].Started) {
				t.Fatalf("entry %d at %s %s", i, e.Due, e.Started)
			}
			e.Due, e.Started = want[i].Due, want[i].Started
			if math.Abs(e.Cost-want[i].Cost) < 1e-9 {
				e.Cost = want[i].Cost
			}
			if e != want[i] {
				t.Fatalf("entry %d: got %+v want %+v", i, e, want[i])
			}
		}
	}
	extended, err := store.Schedule(id)
	if err != nil {
		t.Fatal(err)
	}
	check(extended)
	// Both runs started on one local day: today's sum is theirs, follow-ups
	// included, and not the spend before the first run.
	if day := due.Add(time.Hour).In(time.Local).Format(schedule.DateLayout); day == due.Add(2*time.Hour).In(time.Local).Format(schedule.DateLayout) {
		if extended.Today.Day != day || extended.Today.Runs != 2 || math.Abs(extended.Today.Cost-2.25) > 1e-9 {
			t.Fatalf("today: %+v", extended.Today)
		}
	}
	if err := os.Remove(indexPath(o.Paths.SessionsDir, id)); err != nil {
		t.Fatal(err)
	}
	infoCache.mu.Lock()
	clear(infoCache.entries)
	infoCache.mu.Unlock()
	rebuilt, err := store.Schedule(id)
	if err != nil {
		t.Fatal(err)
	}
	check(rebuilt)
	// The history keeps the latest times only.
	for n := 0; n < scheduleHistory+5; n++ {
		if err := store.SkipSchedule(id, log.ScheduleSkip{Due: due.Add(time.Duration(n) * time.Minute), Reason: "test"}); err != nil {
			t.Fatal(err)
		}
	}
	state, err := store.Schedule(id)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.History) != scheduleHistory || !state.History[len(state.History)-1].Due.Equal(due.Add((scheduleHistory+4)*time.Minute)) {
		t.Fatalf("%d entries, the newest due %s", len(state.History), state.History[len(state.History)-1].Due)
	}
}

func TestScheduledFastForwardKeepsIgnoredFile(t *testing.T) {
	repo, git := gitRepo(t)
	write := func(p, body string) {
		t.Helper()
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(repo, ".gitignore"), "output.txt\n")
	git(repo, "add", ".gitignore")
	git(repo, "commit", "-qm", "Ignore local output")
	o := worktreeOptions(t, repo, fake.Turn{Content: "Done"})
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join(s.Worktree().Path, "output.txt")
	write(path, "only local copy")
	write(filepath.Join(repo, "output.txt"), "base copy")
	git(repo, "add", "-f", "output.txt")
	git(repo, "commit", "-qm", "Track output")
	err = s.SendScheduled("check", log.ScheduleRun{Manual: true})
	if err == nil {
		followBudget(t, s, func(event.Checkpoint) { t.Fatal("checkpoint") })
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "only local copy" {
		t.Fatalf("scheduled run replaced ignored contents with %q", got)
	}
}

// A scheduled task's own spend limit holds from its first run on, with the
// run's limit or without one: the turn stops at whichever it reaches first
// (ADR 49 §9). Each request costs $0.50, and the task spent $1 before the run.
func TestAScheduledTaskKeepsItsOwnSpendLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		own, runs float64
		// requests are those the task has made when each turn has ended: the
		// run's, and a person's message after it.
		afterRun, afterReply int
	}{
		{"the schedule sets none", 2, 0, 4, 4},
		{"the task's is reached first", 2, 5, 4, 4},
		{"the run's is reached first", 9, 1, 4, 4},
		{"neither", 0, 0, 7, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, _, _ := spendRig(t, 0, true, grep("1", "a"), fake.Turn{Content: "looked"},
				grep("2", "b"), grep("3", "c"), grep("4", "d"), grep("5", "e"), fake.Turn{Content: "done"}, fake.Turn{Content: "again"})
			asked := func(p event.Checkpoint) { t.Errorf("asked: %+v", p) }
			s.Send("look around")
			followBudget(t, s, asked)
			if err := s.SetLimits(budget.Task{Cost: tc.own}, "test"); err != nil {
				t.Fatal(err)
			}
			if err := s.SendScheduled("check", log.ScheduleRun{Due: time.Now(), Started: time.Now(), Cost: tc.runs}); err != nil {
				t.Fatal(err)
			}
			followBudget(t, s, asked)
			if requests, _, outcome, _ := spendOf(s); requests != tc.afterRun || (outcome == "spend_limit") != (tc.own+tc.runs > 0) {
				t.Fatalf("the run: %d requests, outcome %s", requests, outcome)
			}
			s.Send("go on")
			followBudget(t, s, asked)
			if requests, _, outcome, _ := spendOf(s); requests != tc.afterReply || (outcome == "spend_limit") != (tc.own+tc.runs > 0) {
				t.Fatalf("the reply: %d requests, outcome %s", requests, outcome)
			}
		})
	}
}
