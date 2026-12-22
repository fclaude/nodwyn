package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
	"github.com/fclaude/nodwyn/internal/config"
	"github.com/fclaude/nodwyn/internal/core"
	"github.com/fclaude/nodwyn/internal/frontend/rpc"
	"github.com/fclaude/nodwyn/internal/guard"
	"github.com/fclaude/nodwyn/internal/keychain"
	"github.com/fclaude/nodwyn/internal/llm"
	"github.com/fclaude/nodwyn/internal/push"
	"github.com/fclaude/nodwyn/test/fakes/logbuf"
	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/ollama"
	fakepush "github.com/fclaude/nodwyn/test/fakes/push"
)

// pushWorld is a daemon that sends to a fake push service, and a console
// other machines reach.
type pushWorld struct {
	t       *testing.T
	ctx     context.Context
	root    string
	service *fakepush.Service
	devices *Devices
	log     *logbuf.Buffer
	host    string
	daemon  *rpc.Client // this computer's own client, which shows no window
}

func newPushWorld(t *testing.T, options core.Options) *pushWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	root := tempRoot(t, "nodwyn-push-")
	options.Paths = config.PathsUnder(filepath.Join(root, "config"), filepath.Join(root, "data"))
	w := &pushWorld{t: t, ctx: ctx, root: root, service: fakepush.New(t), log: &logbuf.Buffer{}, devices: OpenDevices(filepath.Join(options.Paths.ConfigDir, "devices.toml"))}
	socket := filepath.Join(root, "run", "sock")
	listener, err := rpc.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	serving, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	pusher := Pusher{Devices: w.devices, Sender: push.Sender{Transport: w.service.Transport(), Waits: []time.Duration{}}, Log: w.log}
	go func() { done <- rpc.Serve(serving, listener, options, rpc.WithPush(pusher.Tell)) }()
	t.Cleanup(func() {
		stop()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	b := &bridge{ctx: ctx, socket: socket, code: testCode, session: testSession, devices: w.devices}
	server := httptest.NewUnstartedServer(b)
	b.listensAt(server.Listener.Addr().String())
	server.Start()
	t.Cleanup(server.Close)
	w.host = b.local
	if w.daemon, err = rpc.Dial(ctx, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.daemon.Close() })
	return w
}

// pageOf is one open console of a device.
type pageOf struct {
	t    *testing.T
	ctx  context.Context
	conn *websocket.Conn
	id   int
}

// pair pairs a device named name, whose cookie open sends.
func (w *pushWorld) pair(name string) string {
	w.t.Helper()
	invite, _, err := w.devices.Invite(Terminal, false)
	if err != nil {
		w.t.Fatal(err)
	}
	token, err := w.devices.Join(invite, name)
	if err != nil {
		w.t.Fatal(err)
	}
	return token
}

func (w *pushWorld) open(header http.Header) *pageOf {
	w.t.Helper()
	header.Set("Origin", "http://"+w.host)
	conn, _, err := websocket.Dial(w.ctx, "ws://"+w.host+"/socket", &websocket.DialOptions{HTTPHeader: header})
	if err != nil {
		w.t.Fatal(err)
	}
	conn.SetReadLimit(1 << 20)
	w.t.Cleanup(func() { conn.CloseNow() })
	return &pageOf{t: w.t, ctx: w.ctx, conn: conn}
}

func cookie(token string) http.Header { return http.Header{"Cookie": {deviceCookie + "=" + token}} }

// call is a request and the reply to it: its result, or its error's words.
func (p *pageOf) call(method string, params any) (json.RawMessage, string) {
	p.t.Helper()
	p.id++
	if err := wsjson.Write(p.ctx, p.conn, map[string]any{"jsonrpc": "2.0", "id": p.id, "method": method, "params": params}); err != nil {
		p.t.Fatal(err)
	}
	for {
		var r struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := wsjson.Read(p.ctx, p.conn, &r); err != nil {
			p.t.Fatal(err)
		}
		switch {
		case r.ID != p.id:
		case r.Error != nil:
			return nil, r.Error.Message
		default:
			return r.Result, ""
		}
	}
}

func (p *pageOf) ok(method string, params any) json.RawMessage {
	p.t.Helper()
	result, why := p.call(method, params)
	if why != "" {
		p.t.Fatalf("%s: %s", method, why)
	}
	return result
}

// subscribe turns notices on in a browser whose push service is host.
func (w *pushWorld) subscribe(p *pageOf, host string, finished bool) *fakepush.Browser {
	w.t.Helper()
	var key struct{ Key string }
	if err := json.Unmarshal(p.ok("push.key", map[string]any{}), &key); err != nil {
		w.t.Fatal(err)
	}
	browser := w.service.Subscribe(host, key.Key)
	p.ok("push.subscribe", subscriptionOf(browser, finished))
	return browser
}

func subscriptionOf(b *fakepush.Browser, finished bool) map[string]any {
	return map[string]any{"endpoint": b.Endpoint, "p256dh": b.P256DH(), "auth": b.Auth(), "finished": finished}
}

// ask has the task ask a question, and answer says yes to it.
func (w *pushWorld) ask(id, file string) {
	w.t.Helper()
	if err := w.daemon.Call(w.ctx, "session.eval", map[string]any{"id": id, "source": `(fs-write "` + file + `" "x")`}, nil); err != nil {
		w.t.Fatal(err)
	}
	w.until("a question", func() bool { return w.question(id) != "" })
}

func (w *pushWorld) question(id string) string {
	w.t.Helper()
	var items []struct {
		ID      string `json:"id"`
		Pending []struct {
			Payload struct{ ID string } `json:"payload"`
		} `json:"pending"`
	}
	if err := w.daemon.Call(w.ctx, "attention.list", map[string]any{}, &items); err != nil {
		w.t.Fatal(err)
	}
	for _, item := range items {
		if item.ID == id && len(item.Pending) > 0 {
			return item.Pending[0].Payload.ID
		}
	}
	return ""
}

func (w *pushWorld) answer(id string) {
	w.t.Helper()
	if err := w.daemon.Call(w.ctx, "session.answer", map[string]any{"id": id, "prompt_id": w.question(id), "reply": "y"}, nil); err != nil {
		w.t.Fatal(err)
	}
	w.until("the task at rest", func() bool {
		var list []struct {
			ID   string `json:"id"`
			Busy bool   `json:"busy"`
		}
		if err := w.daemon.Call(w.ctx, "session.list", map[string]any{}, &list); err != nil {
			w.t.Fatal(err)
		}
		return len(list) == 1 && !list[0].Busy
	})
}

func (w *pushWorld) until(what string, met func() bool) {
	w.t.Helper()
	for end := time.Now().Add(5 * time.Second); !met(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("no %s", what)
		}
	}
}

func (w *pushWorld) task(repo string) string {
	w.t.Helper()
	must.MkdirAll(w.t, repo, 0o700)
	var info rpc.SessionDetails
	if err := w.daemon.Call(w.ctx, "session.open", map[string]any{"repo": repo}, &info); err != nil {
		w.t.Fatal(err)
	}
	return info.ID
}

func (w *pushWorld) push(name string) *subscription {
	w.t.Helper()
	list, err := w.devices.List()
	if err != nil {
		w.t.Fatal(err)
	}
	for _, d := range list {
		if d.Name == name {
			return d.Push
		}
	}
	return nil
}

func asking() core.Options {
	cfg := config.Default()
	cfg.Approval.Writes = config.ApproveAsk
	return core.Options{Config: cfg}
}

// A phone that turned notices on is told that a task asks while its console
// is closed, once and with nothing of the task that anyone but its browser
// can read, though the keychain is locked. It is told nothing once the
// person turns them off, once the device is revoked, and once its push
// service says the subscription is gone, which is then forgotten.
func TestAClosedConsolesPhoneIsToldOfAQuestion(t *testing.T) {
	w := newPushWorld(t, asking())
	keys := filepath.Join(w.root, "data", "keychain")
	must.MkdirAll(t, filepath.Dir(keys), 0o700)
	if _, err := keychain.Create(keys, keychain.FastKDF, []byte("passphrase")); err != nil {
		t.Fatal(err)
	}
	token := w.pair("phone")
	page := w.open(cookie(token))
	page.ok("session.watch", map[string]any{})
	page.ok("session.showing", map[string]any{"id": "", "visible": true})
	phone := w.subscribe(page, "web.push.apple.com", false)
	id := w.task(filepath.Join(w.root, "secret-project"))

	// Open in the person's hand, nodwyn shows what waits itself.
	w.ask(id, "zero.txt")
	phone.Quiet("while nodwyn was open on it")
	w.answer(id)

	// Put away, it is told: which kind, and which task to open.
	page.ok("session.showing", map[string]any{"id": "", "visible": false})
	page.conn.Close(websocket.StatusNormalClosure, "")
	w.ask(id, "secret-file.txt")
	if got, want := string(phone.Next()), `{"kind":"answer","id":"`+id+`"}`; got != want {
		t.Fatalf("the phone was sent %s, want %s", got, want)
	}
	phone.Quiet("again for the same question")
	w.answer(id)
	// The push service saw nothing of the task, nor of whose nodwyn it is.
	requests := w.service.Requests()
	if len(requests) != 1 {
		t.Fatalf("%d requests, want 1", len(requests))
	}
	r := requests[0]
	seen := r.Host + r.Path + string(r.Body)
	for name, values := range r.Header {
		switch name {
		case "Authorization", "Content-Encoding", "Content-Type", "Content-Length", "Ttl", "Urgency", "User-Agent", "Accept-Encoding":
		default:
			t.Errorf("the push service is sent %s: %v", name, values)
		}
		seen += strings.Join(values, " ")
	}
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{id, "secret-project", "secret-file", "answer", "phone", host} {
		// A host's name of a few letters may turn up in what is random.
		if len(private) > 4 && strings.Contains(seen, private) {
			t.Errorf("the push service can read %q", private)
		}
	}

	// Turned off in the browser's own settings, the service says it is gone.
	phone.Remove()
	w.ask(id, "gone.txt")
	w.until("the subscription forgotten", func() bool { return w.push("phone") == nil })
	w.answer(id)
	if said := w.log.String(); !strings.Contains(said, "phone takes no more notices") || strings.Contains(said, "/send/") {
		t.Fatalf("the log says %q", said)
	}
	sent := len(w.service.Requests())
	w.ask(id, "nobody.txt")
	w.answer(id)
	if n := len(w.service.Requests()); n != sent {
		t.Fatal("a subscription that is gone was sent to again")
	}

	// Turned on again, then off in nodwyn.
	page = w.open(cookie(token))
	phone = w.subscribe(page, "web.push.apple.com", false)
	w.ask(id, "again.txt")
	phone.Next()
	w.answer(id)
	page.ok("push.unsubscribe", map[string]any{})
	if w.push("phone") != nil {
		t.Fatal("turned off, the subscription is kept")
	}
	w.ask(id, "off.txt")
	phone.Quiet("once turned off")
	w.answer(id)

	// Revoked, the device takes its subscription with it.
	phone = w.subscribe(page, "web.push.apple.com", false)
	if err := w.devices.Revoke("phone"); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(w.devices.path); err != nil || strings.Contains(string(raw), "web.push.apple.com") {
		t.Fatalf("a revoked device's subscription is kept: %s %v", raw, err)
	}
	w.ask(id, "revoked.txt")
	phone.Quiet("once revoked")
	w.answer(id)
}

// A finished task is told only to the devices that chose it, and one that
// was not used for so long that it is signed out is told nothing.
func TestOnlyADeviceThatChoseItIsToldATaskFinished(t *testing.T) {
	model := fake.NewT(t, fake.Turn{Content: "done"}, fake.Turn{Content: "done"})
	defer model.Close()
	options := asking()
	options.Config.Control.URL, options.Config.Control.Model = model.URL, "test-model"
	options.Provider = llm.NewOllama(model.URL)
	w := newPushWorld(t, options)
	subscribe := func(name, host string, finished bool) (*pageOf, *fakepush.Browser) {
		page := w.open(cookie(w.pair(name)))
		return page, w.subscribe(page, host, finished)
	}
	page, phone := subscribe("phone", "fcm.googleapis.com", false)
	_, tablet := subscribe("tablet", "updates.push.services.mozilla.com", true)
	_, drawer := subscribe("drawer", "fcm.googleapis.com", true)
	if err := w.devices.change(func(f *deviceFile) error {
		for i := range f.Device {
			if f.Device[i].Name == "drawer" {
				f.Device[i].LastSeen = time.Now().Add(-idleLife - time.Hour)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	id := w.task(filepath.Join(w.root, "repo"))
	send := func() {
		t.Helper()
		if err := w.daemon.Call(w.ctx, "session.send", map[string]any{"id": id, "text": "Say done."}, nil); err != nil {
			t.Fatal(err)
		}
	}
	want := `{"kind":"finished","id":"` + id + `"}`
	send()
	if got := string(tablet.Next()); got != want {
		t.Fatalf("the tablet was sent %s, want %s", got, want)
	}
	phone.Quiet("that a task finished, which it did not choose")
	drawer.Quiet("though it was signed out")

	// Chosen on the phone too, for the subscription it has.
	page.ok("push.subscribe", subscriptionOf(phone, true))
	send()
	if got := string(phone.Next()); got != want {
		t.Fatalf("the phone was sent %s, want %s", got, want)
	}
}

// A page may name any address, so one that is not a push service's is
// refused when it subscribes, and one written into the file is not sent to.
func TestASubscriptionElsewhereIsRefused(t *testing.T) {
	w := newPushWorld(t, asking())
	page := w.open(cookie(w.pair("phone")))
	browser := w.subscribe(page, "fcm.googleapis.com", false)
	for _, endpoint := range []string{"http://fcm.googleapis.com/x", "https://127.0.0.1:7777/x", "https://169.254.169.254/x", "https://fcm.googleapis.com.evil.example/x", ""} {
		sub := subscriptionOf(browser, false)
		sub["endpoint"] = endpoint
		if _, why := page.call("push.subscribe", sub); !strings.Contains(why, "push service") {
			t.Errorf("%q: %q", endpoint, why)
		}
	}
	if sub := w.push("phone"); sub == nil || sub.Endpoint != browser.Endpoint {
		t.Fatalf("a refused subscription changed the one there was: %+v", sub)
	}
	if err := w.devices.change(func(f *deviceFile) error {
		f.Device[0].Push.Endpoint = "https://metadata.internal/x"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	id := w.task(filepath.Join(w.root, "repo"))
	w.ask(id, "one.txt")
	w.until("the refusal in the log", func() bool { return strings.Contains(w.log.String(), "phone was not told") })
	if n := len(w.service.Requests()); n != 0 {
		t.Fatalf("%d requests were made", n)
	}
	w.answer(id)
}

// Notices belong to one paired browser: this computer's console and another
// nodwyn are offered none, a read-only console neither, a browser paired
// again under another name is told once, and none of it is shown to others.
func TestNoticesBelongToAPairedBrowser(t *testing.T) {
	w := newPushWorld(t, asking())
	here := w.open(http.Header{"Authorization": {"Bearer " + testSession}})
	var hello rpc.HelloResult
	if err := json.Unmarshal(here.ok("hello", map[string]any{"protocol": 1}), &hello); err != nil {
		t.Fatal(err)
	}
	b := &bridge{devices: w.devices}
	reader := &bridge{devices: w.devices, readOnly: true}
	for _, method := range []string{"push.key", "push.subscribe", "push.unsubscribe"} {
		for _, offered := range hello.Methods {
			if offered == method {
				t.Errorf("this computer's console is offered %s", method)
			}
		}
		if _, why := here.call(method, map[string]any{}); why == "" {
			t.Errorf("this computer's console may call %s", method)
		}
		if b.allowed(method, caller{link: true, person: true}) || reader.allowed(method, caller{}) {
			t.Errorf("a link or a read-only console may call %s", method)
		}
		if !b.allowed(method, caller{}) || !b.allowed(method, caller{person: true}) {
			t.Errorf("a paired browser may not call %s", method)
		}
	}

	old := w.open(cookie(w.pair("old-name")))
	browser := w.subscribe(old, "web.push.apple.com", false)
	page := w.open(cookie(w.pair("phone")))
	page.ok("push.subscribe", subscriptionOf(browser, false))
	if w.push("old-name") != nil || w.push("phone") == nil {
		t.Fatal("one browser is subscribed under two names")
	}
	before, err := os.Stat(w.devices.path)
	if err != nil {
		t.Fatal(err)
	}
	page.ok("push.subscribe", subscriptionOf(browser, false))
	if after, err := os.Stat(w.devices.path); err != nil || !os.SameFile(before, after) {
		t.Fatalf("a subscription given again wrote the file: %v", err)
	}
	listed, err := w.devices.List()
	if err != nil {
		t.Fatal(err)
	}
	if raw, err := json.Marshal(listed); err != nil || strings.Contains(string(raw), "push") || strings.Contains(string(raw), browser.Auth()) {
		t.Fatalf("devices.list shows a subscription: %s %v", raw, err)
	}
}

// The key and the subscriptions are the person's alone on disk, and a task's
// file tools reach neither.
func TestThePushKeyIsPrivate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	devices := OpenDevices(filepath.Join(home, ".config", "nodwyn", "devices.toml"))
	if _, err := push.EnsureKey(devices.pushKeyFile()); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(devices.pushKeyFile()); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	list := guard.DefaultDenylist()
	for _, path := range []string{devices.pushKeyFile(), devices.path} {
		if list.Denies(path) == "" {
			t.Errorf("a task may name %s", path)
		}
	}
}
