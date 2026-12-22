package rpc

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/keychain"
	"github.com/fclaude/nodwyn/internal/llm"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// pushed collects the notices the daemon sends to other devices.
func pushed() (chan PushNotice, ServeOption) {
	notices := make(chan PushNotice, 16)
	return notices, WithPush(func(_ context.Context, n PushNotice) { notices <- n })
}

// sentAway is the next notice, which must be kind for the task id.
func sentAway(t *testing.T, notices chan PushNotice, kind, id string) PushNotice {
	t.Helper()
	select {
	case n := <-notices:
		if n.Kind != kind || n.ID != id {
			t.Fatalf("sent %+v, want %s for %q", n, kind, id)
		}
		return n
	case <-time.After(5 * time.Second):
		t.Fatalf("not sent %s", kind)
		return PushNotice{}
	}
}

func notSent(t *testing.T, notices chan PushNotice, why string) {
	t.Helper()
	select {
	case n := <-notices:
		t.Fatalf("sent %+v %s", n, why)
	case <-time.After(300 * time.Millisecond):
	}
}

// waiting is the question the task id waits on, which must come.
func waiting(t *testing.T, c *client, id string) string {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var items []struct {
			ID      string `json:"id"`
			Pending []struct {
				Payload struct{ ID string } `json:"payload"`
			} `json:"pending"`
		}
		into(t, c.ok("attention.list", map[string]any{}), &items)
		for _, item := range items {
			if item.ID == id && len(item.Pending) > 0 {
				return item.Pending[0].Payload.ID
			}
		}
	}
	t.Fatal("the task asks nothing")
	return ""
}

func idle(t *testing.T, c *client, id string) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		var list []sessionInfo
		into(t, c.ok("session.list", map[string]any{}), &list)
		for _, item := range list {
			if item.ID == id && !item.Busy {
				return
			}
		}
	}
	t.Fatal("the task is still busy")
}

func device(t *testing.T, path, name string) *client {
	t.Helper()
	c := connect(t, path)
	c.ok("hello", map[string]any{"protocol": 1, "via": "web:" + name})
	return c
}

// A question is sent to the other devices once, each question for itself,
// and not while a window shows the task. A window that is hidden, on another
// page or gone shows nothing, though its connection still watches every task
// and is subscribed to this one, as a phone's is after it was locked.
func TestAQuestionNobodySeesIsSentOnce(t *testing.T) {
	notices, push := pushed()
	path, _ := start(t, options(t), push)
	c := connect(t, path)
	c.hello()
	id := opened(t, c, t.TempDir())
	phone, laptop := device(t, path, "phone"), device(t, path, "laptop")
	for _, window := range []*client{phone, laptop} {
		window.ok("session.watch", map[string]any{})
		window.ok("session.subscribe", map[string]any{"id": id, "after": 0, "limit": 100})
	}
	show := func(window *client, task string, visible bool) {
		t.Helper()
		window.ok("session.showing", map[string]any{"id": task, "visible": visible})
	}
	ask := func(source string) (prompt string) {
		t.Helper()
		eval(c, id, source)
		return waiting(t, c, id)
	}
	answer := func(prompt string) {
		t.Helper()
		c.ok("session.answer", map[string]any{"id": id, "prompt_id": prompt, "reply": "y"})
	}

	// The phone is locked on the task, and the laptop's window is on Home.
	show(phone, id, false)
	show(laptop, "", true)
	first := ask(`(begin (fs-write "one.txt" "1") (fs-write "two.txt" "2"))`)
	if n := sentAway(t, notices, PushAnswer, id); !maps.Equal(n.Open, map[string]bool{"laptop": true}) {
		t.Fatalf("the devices in use are %v, want the laptop alone", n.Open)
	}
	// Whatever else happens while it waits is no new question.
	c.ok("session.rename", map[string]any{"id": id, "title": "Named meanwhile"})
	show(phone, "", false)
	notSent(t, notices, "again for a question already told of")
	// The next question follows at once, in the same turn.
	answer(first)
	second := sentAwayQuestion(t, c, notices, id, first)
	answer(second)
	idle(t, c, id)
	notSent(t, notices, "after an evaluation, which is no work of the task's")

	// A window that shows the task has asked the person itself, and hiding it
	// afterwards asks nothing again.
	show(phone, id, true)
	third := ask(`(fs-write "three.txt" "3")`)
	notSent(t, notices, "while the phone showed the task")
	show(phone, id, false)
	c.ok("session.rename", map[string]any{"id": id, "title": "Named again"})
	notSent(t, notices, "for a question the phone showed")
	answer(third)
	idle(t, c, id)

	// A window closed without a word shows nothing either.
	show(phone, id, true)
	phone.conn.Close()
	// Its end reaches the daemon a moment later: until then it counts.
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		answer(ask(`(fs-write "four.txt" "4")`))
		idle(t, c, id)
		select {
		case n := <-notices:
			if n.Kind != PushAnswer || n.ID != id {
				t.Fatalf("sent %+v", n)
			}
			return
		default:
		}
		if time.Now().After(end) {
			t.Fatal("a window that is gone still keeps questions from the other devices")
		}
	}
}

// sentAwayQuestion waits for the question after previous and its notice.
func sentAwayQuestion(t *testing.T, c *client, notices chan PushNotice, id, previous string) string {
	t.Helper()
	sentAway(t, notices, PushAnswer, id)
	next := waiting(t, c, id)
	if next == previous {
		t.Fatal("told again of the question just answered")
	}
	return next
}

// A client that never says what it shows, a terminal's or the iPhone app's,
// shows the task it is subscribed to.
func TestATerminalOnTheTaskKeepsItsQuestions(t *testing.T) {
	notices, push := pushed()
	path, _ := start(t, options(t), push)
	c := connect(t, path)
	c.hello()
	id := opened(t, c, t.TempDir())
	c.ok("session.subscribe", map[string]any{"id": id, "after": 0, "limit": 100})
	eval(c, id, `(fs-write "one.txt" "1")`)
	waiting(t, c, id)
	notSent(t, notices, "while a terminal was on the task")
}

// A turn that ended by itself is told of once nothing follows it; one a
// person stopped, or watched, is not.
func TestATaskThatFinishedIsSentUnlessStoppedOrWatched(t *testing.T) {
	release := make(chan struct{})
	turn := 0
	model := fake.NewFunc(func(fake.Request) fake.Turn {
		if turn++; turn == 2 {
			<-release
		}
		return fake.Turn{Content: "done"}
	})
	defer model.Close()
	o := options(t)
	o.Config.Control.URL, o.Config.Control.Model = model.URL, "test-model"
	o.Provider = llm.NewOllama(model.URL)
	notices, push := pushed()
	path, _ := start(t, o, push)
	c := connect(t, path)
	c.hello()
	id := opened(t, c, t.TempDir())
	send := func() { t.Helper(); c.ok("session.send", map[string]any{"id": id, "text": "Say done."}) }
	send()
	sentAway(t, notices, PushFinished, id)
	notSent(t, notices, "twice for one turn")

	send()
	c.ok("session.abort", map[string]any{"id": id})
	close(release)
	idle(t, c, id)
	notSent(t, notices, "for a turn a person stopped")

	c.ok("session.showing", map[string]any{"id": id, "visible": true})
	send()
	idle(t, c, id)
	notSent(t, notices, "for a turn that ended before the person's eyes")

	c.ok("session.showing", map[string]any{"id": "another", "visible": true})
	send()
	sentAway(t, notices, PushFinished, id)
}

// Locked keys holding back a scheduled run are told of too, by a daemon whose
// keychain is locked, once until it is unlocked.
func TestLockedKeysAreSentToTheOtherDevices(t *testing.T) {
	notices, push := pushed()
	o := options(t)
	s := schedulerServer(t, o)
	push(s)
	now := time.Now().Truncate(time.Minute)
	scheduledTask(t, s, now)
	s.options.Config.Control = config.Model{Provider: "openai", URL: "http://127.0.0.1:1/v1", Model: "m", Credential: "model-key"}
	if err := os.MkdirAll(filepath.Dir(o.Paths.Keychain), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := keychain.Create(o.Paths.Keychain, keychain.FastKDF, []byte("passphrase")); err != nil {
		t.Fatal(err)
	}
	tickSchedule(s, now)
	sentAway(t, notices, PushKeys, "")
	tickSchedule(s, now.Add(time.Hour))
	notSent(t, notices, "a second time while the keychain stayed locked")
}
