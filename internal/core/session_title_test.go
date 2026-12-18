package core

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// titleRig is newRig for a session that offers the model name-task, as the
// daemon's sessions do (Options.Titles), or not.
func titleRig(t *testing.T, titles bool, turns ...fake.Turn) *rig {
	t.Helper()
	return titleRigAnswering(t, titles, true, turns...)
}

// titleRigAnswering is titleRig whose confirms are declined (noConfirm) or
// asked, as a scheduled program's session's are.
func titleRigAnswering(t *testing.T, titles, noConfirm bool, turns ...fake.Turn) *rig {
	t.Helper()
	repo := t.TempDir()
	must.WriteFile(t, filepath.Join(repo, "main.go"), []byte("package main\n"), 0o644)
	srv := fake.NewT(t, turns...)
	t.Cleanup(srv.Close)
	cfg := config.Default()
	cfg.Control.URL = srv.URL
	cfg.Control.Model = "test-model"
	logb := &logbuf.Buffer{}
	s, err := New(Options{Config: cfg, Repo: repo, Version: "test", Provider: llm.NewOllama(srv.URL), NoConfirm: noConfirm, LogWriter: logb, Titles: titles})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &rig{t: t, s: s, srv: srv, repo: config.CanonicalPath(repo), logb: logb}
}

// send sends text and waits for the turn to end.
func (r *rig) send(text string) {
	r.t.Helper()
	if err := r.s.Send(text); err != nil {
		r.t.Fatal(err)
	}
	r.drain("n")
}

// titles are the session.title records in the rig's log, and the session's
// listing as the log makes it.
func (r *rig) titles() ([]log.SessionTitle, SessionInfo) {
	r.t.Helper()
	evs, err := log.Read(bytes.NewReader(r.logb.Bytes()))
	if err != nil {
		r.t.Fatal(err)
	}
	var titles []log.SessionTitle
	var f infoFold
	for _, ev := range evs {
		if err := f.observe(ev.Session, ev); err != nil {
			r.t.Fatal(err)
		}
		if ev.Kind == log.KindSessionTitle {
			var p log.SessionTitle
			if err := ev.Decode(&p); err != nil {
				r.t.Fatal(err)
			}
			titles = append(titles, p)
		}
	}
	return titles, f.Info
}

// messages are a request's messages as role and content.
func messages(t *testing.T, req fake.Request) []struct{ Role, Content string } {
	t.Helper()
	var out []struct{ Role, Content string }
	for _, raw := range req.Messages {
		var m struct{ Role, Content string }
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// offers says whether a request offers the tool name.
func offers(req fake.Request, name string) bool {
	for _, raw := range req.Tools {
		if strings.Contains(string(raw), `"name":"`+name+`"`) {
			return true
		}
	}
	return false
}

const longFirst = "hey, so the login page keeps sending me back to / after I sign in, can you look at it and fix whatever is wrong please"

// naming is a reply that calls name-task with title next to the first step.
func naming(title string) fake.Turn {
	return fake.Turn{ToolCalls: []fake.ToolCall{
		{ID: "n", Name: "name-task", Args: map[string]any{"title": title}},
		{ID: "l", Name: "fs-list", Args: map[string]any{"path": "."}},
	}}
}

// The model names a task in its first reply, beside its first step: the
// task is listed by that name rather than by the message cut down, and the
// name cost no request of its own.
func TestModelNamesTaskInItsFirstReply(t *testing.T) {
	r := titleRig(t, true, naming("Fix login redirect"), fake.Turn{Content: "Looked at it."})
	r.send(longFirst)
	titles, info := r.titles()
	if len(titles) != 1 || titles[0].Title != "Fix login redirect" || titles[0].Actor != "model" {
		t.Fatalf("session.title records = %+v, want one {model, Fix login redirect}", titles)
	}
	if got := info.Title(); got != "Fix login redirect" {
		t.Fatalf("Title() = %q, want the model's title", got)
	}
	if len(r.srv.Requests) != 2 {
		t.Fatalf("%d requests, want the turn's two: naming asks nothing of its own", len(r.srv.Requests))
	}
	first := r.srv.Requests[0]
	if !offers(first, "name-task") {
		t.Error("the first request does not offer name-task")
	}
	var told bool
	for _, m := range messages(t, first) {
		told = told || (m.Role == "system" && strings.Contains(m.Content, "names the task: call name-task"))
	}
	if !told {
		t.Error("the system prompt does not ask for the name")
	}
	if !strings.Contains(string(r.srv.Requests[1].Raw), "Named.") {
		t.Error("the model was not told the task is named")
	}
}

// A session the daemon did not open is offered no such tool and its prompt
// does not mention it, so a model scripted request by request and a
// project's tool list are as they were.
func TestNameTaskIsOfferedOnlyWhereTitlesAre(t *testing.T) {
	r := titleRig(t, false, fake.Turn{Content: "Looked."})
	r.send(longFirst)
	first := r.srv.Requests[0]
	if offers(first, "name-task") {
		t.Error("name-task is offered without Options.Titles")
	}
	for _, m := range messages(t, first) {
		if strings.Contains(m.Content, "name-task") {
			t.Errorf("the prompt names a tool that is not offered: %.80s", m.Content)
		}
	}
}

// The task is named once. A name a person or a workflow gave, and one a
// person took back with an empty name, are not replaced by a later call,
// and the model is told so.
func TestNameTaskKeepsExistingName(t *testing.T) {
	for name, named := range map[string][]log.SessionTitle{
		"a person's":   {{Actor: "local", Title: "My name"}},
		"a workflow's": {{Actor: "workflow", Title: "My name"}},
		"taken back":   {{Actor: "local", Title: "My name"}, {Actor: "local", Title: ""}},
		"its own":      {{Actor: "model", Title: "My name"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := titleRig(t, true, naming("Fix login redirect"), fake.Turn{Content: "Looked."})
			for _, n := range named {
				if _, err := r.s.Record(log.KindSessionTitle, n); err != nil {
					t.Fatal(err)
				}
			}
			r.send(longFirst)
			titles, info := r.titles()
			if len(titles) != len(named) {
				t.Fatalf("records = %+v, want only %+v", titles, named)
			}
			if want := named[len(named)-1].Title; want != "" && info.Title() != want {
				t.Fatalf("Title() = %q, want %q kept", info.Title(), want)
			}
			if !strings.Contains(string(r.srv.Requests[1].Raw), "has a name already") {
				t.Error("the model was not told the task has a name")
			}
		})
	}
}

// A model that never calls it, or calls it with nothing, leaves the task
// read by its first message as before, and the turn goes on.
func TestNameTaskFallsBackToTheFirstMessage(t *testing.T) {
	for name, first := range map[string]fake.Turn{
		"not called": {ToolCalls: []fake.ToolCall{{ID: "l", Name: "fs-list", Args: map[string]any{"path": "."}}}},
		"blank":      naming(" \n\t "),
	} {
		t.Run(name, func(t *testing.T) {
			r := titleRig(t, true, first, fake.Turn{Content: "Looked."})
			r.send("Fix the login redirect. It sends me back to / after I sign in")
			titles, info := r.titles()
			if len(titles) != 0 {
				t.Fatalf("records = %+v, want none", titles)
			}
			if got := info.Title(); got != "Fix the login redirect" {
				t.Fatalf("Title() = %q, want the first sentence", got)
			}
		})
	}
}

// A name is made a title as a person's is made one: its whitespace
// collapsed, without the quotes and the full stop a model puts around one,
// and no longer than a name may be.
func TestCleanTitle(t *testing.T) {
	for reply, want := range map[string]string{
		"  \"Fix\n login   redirect.\" ":  "Fix login redirect",
		"  Fix   login\tredirect  ":       "Fix login redirect",
		"\n\n**`Fix login redirect.`**\n": "Fix login redirect",
		"\u201cFix login redirect\u201d":  "Fix login redirect",
		" \n \t ":                         "",
	} {
		if got := cleanTitle(reply); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", reply, got, want)
		}
	}
	long := cleanTitle(strings.Repeat("word ", 40))
	if n := utf8.RuneCountInString(long); n > maxTitle || n < maxTitle/2 || strings.HasSuffix(long, " ") {
		t.Errorf("a 200-character reply became %d characters: %q", n, long)
	}
}

// The system prompt tells the model to name the task in its first reply,
// whatever tools a request offers, so a request that offered none (a
// program's model-turn with '((tools . #f))) still drew a name-task call,
// and no text. Such a request now offers name-task alone: the reply's call
// is run, the task is named, the model is asked for its next reply, as after
// any call, and the program sees that reply's text and no call. The offer
// is recorded as it was sent, so replay rebuilds the request.
func TestARequestWithoutToolsStillOffersNameTask(t *testing.T) {
	r := titleRigAnswering(t, true, false,
		fake.Turn{Content: "I'll name the task, then say hi.", ToolCalls: []fake.ToolCall{{ID: "n", Name: "name-task", Args: map[string]any{"title": "Say hello back"}}}},
		fake.Turn{Content: "hi"})
	src := `(add-message "Say hi.")
(let ((reply (model-turn "control" '((tools . #f)))))
  (list (assoc-ref reply 'content) (length (assoc-ref reply 'tool-calls '()))))`
	// As a schedule's or a workflow's program runs: in a turn of its own.
	if err := r.s.EvalScheduled(src, log.ScheduleRun{Started: time.Now(), Manual: true, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	first := r.srv.Requests[0]
	if len(first.Tools) != 1 || !offers(first, "name-task") {
		t.Fatalf("the request offered %d tools; want name-task alone", len(first.Tools))
	}
	if titles, _ := r.titles(); len(titles) != 1 || titles[0].Title != "Say hello back" {
		t.Fatalf("session.title records = %+v", titles)
	}
	var req log.LLMReq
	var result log.EvalResult
	seenReq := false
	for _, ev := range r.logged() {
		switch ev.Kind {
		case log.KindLLMReq:
			if !seenReq {
				_ = ev.Decode(&req)
				seenReq = true
			}
		case log.KindEvalResult:
			_ = ev.Decode(&result)
		}
	}
	if req.NoTools || len(req.OfferedTools) != 1 || req.OfferedTools[0] != "name-task" {
		t.Fatalf("the recorded offer: no_tools %v, offered %v", req.NoTools, req.OfferedTools)
	}
	if result.Error != "" || result.Value != `("hi" 0)` {
		t.Fatalf("the program saw %q (%s)", result.Value, result.Error)
	}
}

// Where the prompt does not name the tool, or the caller offered it itself,
// a request is sent as it was asked.
func TestNameTaskIsAddedOnlyWhereThePromptAsksForIt(t *testing.T) {
	r := titleRigAnswering(t, false, false, fake.Turn{Content: "hi"})
	if err := r.s.EvalScheduled(`(add-message "Say hi.") (model-turn "control" '((tools . #f)))`, log.ScheduleRun{Started: time.Now(), Manual: true, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if n := len(r.srv.Requests[0].Tools); n != 0 {
		t.Fatalf("a session without titles was offered %d tools", n)
	}
}

// Once the task has a name, a request that restricts its tools is sent as
// asked: a stop report late in a task is not offered name-task.
func TestARestrictedRequestAfterTheNameOffersNoNameTask(t *testing.T) {
	r := titleRigAnswering(t, true, false, fake.Turn{Content: "first"})
	if _, err := r.s.Record(log.KindSessionTitle, log.SessionTitle{Actor: "test", Title: "Already named"}); err != nil {
		t.Fatal(err)
	}
	if err := r.s.EvalScheduled(`(add-message "Say hi.") (model-turn "control" '((tools . #f)))`, log.ScheduleRun{Started: time.Now(), Manual: true, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if n := len(r.srv.Requests[0].Tools); n != 0 {
		t.Fatalf("a named task's restricted request offered %d tools", n)
	}
}

// A reply that only names the task means to answer after the call's result,
// as a reply to a call does; asked once, the program got no text (the live
// suite against a 27B model). model-turn asks once more, now with the task
// named, so with the tools the caller asked for: none.
func TestAReplyThatOnlyNamesTheTaskIsAskedAgain(t *testing.T) {
	r := titleRigAnswering(t, true, false,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "n", Name: "name-task", Args: map[string]any{"title": "Confirm the agent is ready"}}}},
		fake.Turn{Content: "ready"})
	src := `(add-message "Reply with the single word ready.")
(let ((reply (model-turn "control" '((tools . #f)))))
  (list (assoc-ref reply 'content) (length (assoc-ref reply 'tool-calls '()))))`
	if err := r.s.EvalScheduled(src, log.ScheduleRun{Started: time.Now(), Manual: true, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if len(r.srv.Requests) != 2 || len(r.srv.Requests[1].Tools) != 0 {
		t.Fatalf("%d requests; want two, the second offering no tools", len(r.srv.Requests))
	}
	if !strings.Contains(string(r.srv.Requests[1].Raw), "Named.") {
		t.Error("the second request does not carry the name-task call's result")
	}
	var result log.EvalResult
	for _, ev := range r.logged() {
		if ev.Kind == log.KindEvalResult {
			_ = ev.Decode(&result)
		}
	}
	if result.Error != "" || result.Value != `("ready" 0)` {
		t.Fatalf("the program saw %q (%s)", result.Value, result.Error)
	}
}

// The reply after naming the task can be empty as well: the flash model on
// the Gitea runner named the task, then replied with nothing, and the
// program got "" (run 40635). That reply is asked again once, as an empty
// plain reply is, and the third reply is the one returned.
func TestAnEmptyReplyAfterNamingTheTaskIsAskedAgain(t *testing.T) {
	r := titleRigAnswering(t, true, false,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "n", Name: "name-task", Args: map[string]any{"title": "Confirm the agent is ready"}}}},
		fake.Turn{Content: ""},
		fake.Turn{Content: "ready"})
	src := `(add-message "Reply with the single word ready.")
(let ((reply (model-turn "control" '((tools . #f)))))
  (list (assoc-ref reply 'content) (length (assoc-ref reply 'tool-calls '()))))`
	if err := r.s.EvalScheduled(src, log.ScheduleRun{Started: time.Now(), Manual: true, Actor: "test"}); err != nil {
		t.Fatal(err)
	}
	r.drain("n")
	if len(r.srv.Requests) != 3 || len(r.srv.Requests[2].Tools) != 0 {
		t.Fatalf("%d requests; want three, the last offering no tools", len(r.srv.Requests))
	}
	var result log.EvalResult
	for _, ev := range r.logged() {
		if ev.Kind == log.KindEvalResult {
			if err := ev.Decode(&result); err != nil {
				t.Fatal(err)
			}
		}
	}
	if result.Error != "" || result.Value != `("ready" 0)` {
		t.Fatalf("the program saw %q (%s)", result.Value, result.Error)
	}
}

// A model may answer a request that offered no tools with a call. The
// program never asked for it and has nothing to answer it with, so
// add-message answers it as not run; before, the program ended there (the
// live suite's workflow program). A call that was offered still has to be
// run or skipped first.
func TestAddMessageAnswersACallTheRequestDidNotOffer(t *testing.T) {
	stray := fake.Turn{ToolCalls: []fake.ToolCall{{ID: "w", Name: "fs-write", Args: map[string]any{"path": "stray.txt", "content": "no"}}}}
	for _, c := range []struct{ name, tools, want string }{
		{"no tools", "#f", `"word"`},
		{"other tools", `("fs-read")`, `"word"`},
		{"offered", `("fs-write")`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			turns := []fake.Turn{stray}
			if c.want != "" {
				turns = append(turns, fake.Turn{Content: "word"})
			}
			r := titleRigAnswering(t, true, false, turns...)
			if _, err := r.s.Record(log.KindSessionTitle, log.SessionTitle{Actor: "test", Title: "Already named"}); err != nil {
				t.Fatal(err)
			}
			src := `(add-message "Reply with the word.")
(model-turn "control" '((tools . ` + c.tools + `)))
(add-message "Reply in plain text.")
(assoc-ref (model-turn "control" '((tools . #f))) 'content)`
			if err := r.s.EvalScheduled(src, log.ScheduleRun{Started: time.Now(), Manual: true, Actor: "test"}); err != nil {
				t.Fatal(err)
			}
			r.drain("n")
			var result log.EvalResult
			answered, ran := 0, 0
			for _, ev := range r.logged() {
				switch ev.Kind {
				case log.KindEvalResult:
					if err := ev.Decode(&result); err != nil {
						t.Fatal(err)
					}
				case log.KindToolResult:
					var res log.ToolResult
					if err := ev.Decode(&res); err != nil {
						t.Fatal(err)
					}
					if res.ID == "w" {
						answered++
						if res.OK {
							ran++
						}
					}
				}
			}
			if ran != 0 {
				t.Fatal("the stray call ran")
			}
			if c.want == "" {
				if !strings.Contains(result.Error, "unanswered; run or skip them first") {
					t.Fatalf("an offered call left unanswered: %q (%s)", result.Value, result.Error)
				}
				return
			}
			if result.Error != "" || result.Value != c.want || answered != 1 {
				t.Fatalf("the program saw %q (%s); the call has %d results, want 1", result.Value, result.Error, answered)
			}
		})
	}
}
