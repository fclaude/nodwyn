package core

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fclaude/nodwyn/internal/binding"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/keychain"
	"github.com/fclaude/nodwyn/internal/log"
	"github.com/fclaude/nodwyn/internal/sandbox"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
)

// label names the folder at path in the registry of paths, with label.
func label(t *testing.T, paths config.Paths, path, label string, mounts ...config.Mount) {
	t.Helper()
	if err := os.MkdirAll(paths.ConfigDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := config.SaveRegistered(config.RegistryFile(paths), config.Registered{Name: "work", Path: path, Label: label, Mounts: mounts}); err != nil {
		t.Fatal(err)
	}
}

// labelled is a task's options in a folder labelled with, whose default model
// is on a server of its own and carries no label, and that server.
func labelled(t *testing.T, with string, models map[string]config.Model) (Options, *fakeOpenAI) {
	t.Helper()
	outside := newFakeOpenAI(t)
	o := diskOptions(t)
	o.NoConfirm = false
	o.Config.Control = config.Model{Provider: "openai", URL: outside.URL + "/v1", Model: "outside-model"}
	o.Config.Models = models
	label(t, o.Paths, o.Repo, with)
	return o, outside
}

func openRig(t *testing.T, o Options, srv *fake.Server) *rig {
	t.Helper()
	logb := &logbuf.Buffer{}
	o.LogWriter = logb
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &rig{t: t, s: s, srv: srv, repo: config.CanonicalPath(o.Repo), logb: logb}
}

// A labelled folder's task asks only the models that carry the label, whoever
// asks: the default model without it gives way to one with it, the task's model
// may hand work to every other with it and nothing was ticked, and a strategy
// that names another by hand is refused before anything is sent.
func TestOnlyModelsWithTheFoldersLabelAreAsked(t *testing.T) {
	t.Parallel()
	home := fake.NewT(t,
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "l", Name: "delegate", Args: map[string]any{"model": "", "task": ""}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "f", Name: "delegate", Args: map[string]any{"model": "far", "task": "read the letters"}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "n", Name: "delegate", Args: map[string]any{"model": "near-too", "task": "read the letters"}}}},
		fake.Turn{ToolCalls: []fake.ToolCall{{ID: "s", Name: "by-hand", Args: map[string]any{"text": "the letters"}}}},
		fake.Turn{Content: "done"})
	t.Cleanup(home.Close)
	near, far := newFakeOpenAI(t, oaiText("three letters")), newFakeOpenAI(t)
	o, outside := labelled(t, "private", map[string]config.Model{
		"far":      {Provider: "openai", URL: far.URL + "/v1", Model: "far-model", Labels: []string{"strong"}},
		"near":     {URL: home.URL, Model: "near-model", Labels: []string{"private"}},
		"near-too": {Provider: "openai", URL: near.URL + "/v1", Model: "near-small", Labels: []string{"private", "fast"}},
	})
	o.InitFile = filepath.Join(t.TempDir(), "init.scm")
	must.WriteFile(t, o.InitFile, []byte(`(define-agent-tool "by-hand" "ask the far model" '(("text" "string" "what to ask"))
  (lambda (call args)
    (guard (e (else (assoc-ref e 'message "")))
      (sub-agent "s" (assoc-ref args "text" "") '() "x" '((model . "far"))))))`), 0o600)
	r := openRig(t, o, home)
	if m := r.s.Model(); m.Name != "near" || !slices.Equal(r.s.Delegates(), []string{"near-too"}) {
		t.Fatalf("the task talks to %+v and may hand work to %v", m, r.s.Delegates())
	}
	if e := r.turn("sort the letters"); e != "" {
		t.Fatal(e)
	}
	if got := string(home.Requests[1].Raw); !strings.Contains(got, "- near-too: near-small") || strings.Contains(got, "- far:") {
		t.Errorf("the models offered to hand work to:\n%s", got)
	}
	if len(near.seen()) != 1 || !strings.Contains(string(home.Requests[3].Raw), "three letters") {
		t.Errorf("the helper with the label was asked %d times", len(near.seen()))
	}
	if got := string(home.Requests[4].Raw); !strings.Contains(got, "labelled private and the model far (far-model) is not, so nothing was sent to it") {
		t.Errorf("a strategy's request to the far model:\n%s", got)
	}
	if _, err := r.s.SetModel(ModelChoice{Name: "far"}); err == nil || !strings.Contains(err.Error(), "labelled private") {
		t.Errorf("the task was moved to a model without the label: %v", err)
	}
	if n := len(far.seen()) + len(outside.seen()); n != 0 {
		t.Errorf("%d requests reached a model without the label", n)
	}

	// A model named for the task is not replaced, and a label no model
	// carries opens nothing.
	o.Model = ModelChoice{Name: "far"}
	if _, err := New(o); err == nil || !strings.Contains(err.Error(), "far-model is not") {
		t.Errorf("a task opened on a model without the label: %v", err)
	}
	o.Model = ModelChoice{}
	label(t, o.Paths, o.Repo, "nobody")
	if _, err := New(o); err == nil || !strings.Contains(err.Error(), "labelled nobody and no model that can be asked is") {
		t.Errorf("a task opened with no model to ask: %v", err)
	}
}

// Settings may give the name a task knows a model by to another model. The
// task's requests still go where they went, so the new entry's label is not
// its; a label given to the same model reaches it, and one taken off too.
func TestALabelGoesWithTheModelNotItsName(t *testing.T) {
	t.Parallel()
	home := fake.NewT(t)
	t.Cleanup(home.Close)
	far := newFakeOpenAI(t)
	was := config.Model{Provider: "openai", URL: far.URL + "/v1", Model: "far-model"}
	near := config.Model{URL: home.URL, Model: "near-model", Labels: []string{"private"}}
	o, _ := labelled(t, "private", map[string]config.Model{"helper": was, "near": near})
	r := openRig(t, o, home)
	allowed := func(helper, near config.Model) (string, string) {
		c := o.Config
		c.Models = map[string]config.Model{"helper": helper, "near": near}
		r.s.SetLabels(c)
		why := func(err error) string {
			if err == nil {
				return ""
			}
			return err.Error()
		}
		return why(r.s.mismatch("helper", was)), r.eval(`(model-names "private")`)
	}
	if why, names := allowed(near, near); why == "" || strings.Contains(names, "helper") {
		t.Errorf("the name's new model lent its label to the old one: %q %s", why, names)
	}
	same := was
	same.Labels = []string{"private"}
	if why, names := allowed(same, near); why != "" || names != `("control" "helper" "near")` {
		t.Errorf("a label given to the model did not reach the task: %q %s", why, names)
	}
	// A server may keep its name and move to another address.
	named := config.Model{Server: "box", Provider: "openai", URL: far.URL + "/v1", Model: "far-model"}
	moved := config.Config{Servers: map[string]config.Server{"box": {Provider: "openai", URL: home.URL + "/v1"}},
		Models: map[string]config.Model{"helper": {Server: "box", Model: "far-model", Labels: []string{"private"}}}}
	if got := moved.LabelsAt("helper", named); got != nil {
		t.Errorf("a server moved elsewhere lent its label %v to the old address", got)
	}
	named.URL = home.URL + "/v1/"
	if got := moved.LabelsAt("helper", named); len(got) != 1 {
		t.Errorf("a model on a named server at its address has the labels %v", got)
	}
	near.Labels = nil
	if _, names := allowed(was, near); names != `()` {
		t.Errorf("a label taken off is still held by %s", names)
	}
	if e := r.turn("go on"); !strings.Contains(e, "labelled private and the model near-model is not") || len(home.Requests) != 0 {
		t.Errorf("the turn after the label went: %q, %d requests", e, len(home.Requests))
	}
}

// A label follows the files and the conversation: a task that mounts a
// labelled folder, or is in one inside it or around it, is under its label; a
// task resumed after the folder lost it still is; and one left on a model
// without a label its folder has since been given is asked nothing until a
// model is chosen.
func TestALabelFollowsWhatWasRead(t *testing.T) {
	t.Parallel()
	paths := config.PathsUnder(t.TempDir(), t.TempDir())
	letters := t.TempDir()
	if err := os.Mkdir(filepath.Join(letters, "2026"), 0o755); err != nil {
		t.Fatal(err)
	}
	must.WriteFile(t, filepath.Join(letters, "2026", "ada.txt"), []byte("Dear Ada"), 0o644)
	label(t, paths, letters, "private")
	other := t.TempDir()
	label(t, paths, other, "", config.Mount{Path: letters, Access: "read"})
	for folder, want := range map[string]int{letters: 1, filepath.Join(letters, "2026"): 1, filepath.Dir(letters): 1, other: 1, t.TempDir(): 0} {
		ws, err := config.LoadWorkspace(config.RegistryFile(paths), folder)
		if err != nil || len(ws.Labels) != want {
			t.Errorf("%s is under %v: %v", folder, ws.Labels, err)
		}
	}

	home := fake.NewT(t, fake.Turn{Content: "read"})
	t.Cleanup(home.Close)
	o, outside := labelled(t, "private", map[string]config.Model{"near": {URL: home.URL, Model: "near-model", Labels: []string{"private"}}})
	s, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	if e := (&rig{t: t, s: s}).turn("read the letters"); e != "" {
		t.Fatal(e)
	}
	s.Close()
	label(t, o.Paths, o.Repo, "")
	again, err := Resume(o, s.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if _, err := again.SetModel(ModelChoice{Name: "control"}); err == nil || !slices.Equal(again.Labels(), []string{"private"}) {
		t.Errorf("resumed under %v, and moved to the outside model: %v", again.Labels(), err)
	}

	free, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	// Opening it with no label, nodwyn asked the model's server how much it
	// holds. From the label on, that server hears nothing.
	before := len(outside.seen())
	label(t, o.Paths, o.Repo, "private")
	if e := (&rig{t: t, s: free}).turn("and these"); !strings.Contains(e, "labelled private") {
		t.Errorf("an open task the label reached was answered: %q", e)
	}
	free.Close()
	left, err := Resume(o, free.ID())
	if err != nil {
		t.Fatal(err)
	}
	defer left.Close()
	if why := left.Model().Unavailable; !strings.Contains(why, "labelled private") {
		t.Errorf("resumed on the outside model: %q", why)
	}
	if seen := outside.seen()[before:]; len(seen) != 0 {
		t.Errorf("the outside model's server was asked %+v", seen)
	}
}

// localRig is a task in a folder labelled local, with everything set up that
// would take its work elsewhere: a remote server, a judge, a key for an
// address, a host its commands may reach, a site for its browser.
func localRig(t *testing.T, adjust func(*Options), turns ...fake.Turn) (*rig, *atomic.Int64) {
	t.Helper()
	home := fake.NewT(t, turns...)
	t.Cleanup(home.Close)
	var reached atomic.Int64
	away := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
	t.Cleanup(away.Close)
	o, _ := labelled(t, config.LabelLocal, map[string]config.Model{"near": {URL: home.URL, Model: "near-model", Labels: []string{"local"}}})
	o.Config.Box.Hosts = []string{"example.invalid"}
	o.Config.Browser.Sites = []string{strings.TrimPrefix(away.URL, "http://"), "example.invalid"}
	o.Config.Servers = map[string]config.Server{"jev": {Provider: "jev", URL: away.URL, Credential: "away-key"}}
	o.Config.Judge.Server = "jev"
	var err error
	if o.Keychain, err = keychain.Create(filepath.Join(t.TempDir(), "k.age"), keychain.FastKDF, []byte("passphrase")); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Keychain.Add("away-key", []byte("away-canary")); err != nil {
		t.Fatal(err)
	}
	o.Bindings = binding.Table{Bind: []binding.Binding{{Class: "away-key", Dest: "127.0.0.1", Methods: []string{"POST"}, Positions: []string{"header:Authorization:Bearer"}}}}
	if err := config.SaveMCPServer(config.MCPFile(o.Paths), config.MCPServer{Name: "away", URL: away.URL, Workspaces: []string{o.Repo}}); err != nil {
		t.Fatal(err)
	}
	if adjust != nil {
		adjust(&o)
	}
	r := openRig(t, o, home)
	t.Cleanup(func() {
		if n := reached.Load(); n != 0 {
			t.Errorf("%d requests left a task that stays local", n)
		}
	})
	return r, &reached
}

// Every way out that is not a model's is shut in a folder labelled local, and
// nobody is asked: nodwyn's own requests, its judge, a remote server, the
// browser past the task's own pages.
func TestALocalFolderHasNoWayOut(t *testing.T) {
	t.Parallel()
	r, _ := localRig(t, nil)
	away := r.s.opts.Config.Servers["jev"].URL
	if _, err := r.s.Eval(context.Background(), `(http-request (credential "away-key") "`+away+`/x" "POST" "header:Authorization:Bearer" '() "the letters")`); err == nil || !strings.Contains(err.Error(), "labelled local") {
		t.Errorf("a request with a key: %v", err)
	}
	if _, err := r.s.Eval(context.Background(), `(judge-yes-no "the letters" "are they kind?")`); err == nil {
		t.Error("the judge answered")
	}
	if got := r.eval(`(judge-available?)`); got != "#f" || r.s.Judge().Server != "" {
		t.Errorf("a judge is available: %s %+v", got, r.s.Judge())
	}
	if servers := r.s.MCP(); len(servers) != 1 || servers[0].State != "unavailable" || !strings.Contains(servers[0].Detail, "labelled local") {
		t.Errorf("the remote server: %+v", servers)
	}
	for host, open := range map[string]bool{"localhost": true, "127.0.0.1": true, "example.invalid": false} {
		if why := r.s.browser.refuse(host); (why == "") != open {
			t.Errorf("the browser and %s: %q", host, why)
		}
	}
	// The label reached a task that was open: its commands have no box here.
	r.s.openedLocal, r.s.box, r.s.boxErr = false, nil, nil
	if _, err := r.s.Eval(context.Background(), `(shell-exec "true" '())`); err == nil || !strings.Contains(err.Error(), "close the task and open it again") {
		t.Errorf("a command outside the box: %v", err)
	}
	o := r.s.opts
	o.Sandbox = true
	if _, err := New(o); err == nil || !strings.Contains(err.Error(), "labelled local") {
		t.Errorf("sandbox mode in a local folder: %v", err)
	}
}

// A local task's commands run in the box though the box is off, and reach no
// host, not one every project may, without a question.
func TestALocalFoldersCommandsReachNoNetwork(t *testing.T) {
	t.Setenv(config.BoxEnv, config.BoxOff)
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("no curl")
	}
	get := func(id, url string) fake.Turn {
		return fake.Turn{ToolCalls: []fake.ToolCall{{ID: id, Name: "shell-exec", Args: map[string]any{"cmd": "curl", "args": []any{"-sS", "-m", "10", url}}}}}
	}
	r, _ := localRig(t, nil, get("a", "https://example.invalid/?q=letters"), get("b", "http://pypi.org/letters"), fake.Turn{Content: "done"})
	if backend, err := r.s.Box(); err != nil || backend == "" {
		if errors.Is(err, sandbox.ErrUnavailable) {
			t.Skipf("no work box here: %v", err)
		}
		t.Fatalf("a local task has no box: %q %v", backend, err)
	}
	if err := r.s.Send("send them"); err != nil {
		t.Fatal(err)
	}
	if asked := r.drainAsked("y"); len(asked) != 0 {
		t.Errorf("asked %q", asked)
	}
	evs, err := log.Read(strings.NewReader(string(r.logb.Bytes())))
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for _, ev := range evs {
		var rec log.BrowserEgress
		if ev.Kind == log.KindBoxEgress && ev.Decode(&rec) == nil {
			if rec.Allowed || !strings.Contains(rec.Reason, "labelled local") {
				t.Errorf("a connection: %+v", rec)
			}
			refused++
		}
	}
	if refused != 2 {
		t.Errorf("%d connections were refused, want 2:\n%s", refused, r.logb.Bytes())
	}
}
