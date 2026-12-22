package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fclaude/nodwyn/test/fakes/must"
	fake "github.com/fclaude/nodwyn/test/fakes/push"
)

func raw(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The example of RFC 8291 (section 5 and appendix A), byte for byte.
func TestAMessageIsEncryptedAsRFC8291sExampleIs(t *testing.T) {
	sender, err := ecdh.P256().NewPrivateKey(raw(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	sub := Subscription{
		P256DH: "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth:   "BTBZMqHH6r4Tts7J_aSIgg",
	}
	got, err := seal([]byte("When I grow up, I want to be a watermelon"), sub, sender, raw(t, "DGv6ra1nlYgDCS1FRnbzlw"), 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if s := base64.RawURLEncoding.EncodeToString(got); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
}

// A browser reads what is sent, the service is told nothing of it, and two
// messages of different lengths look the same length to the service.
func TestABrowserReadsWhatTheServiceCannot(t *testing.T) {
	key, err := EnsureKey(filepath.Join(t.TempDir(), "config", "push-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	service := fake.New(t)
	sender := Sender{Transport: service.Transport()}
	for _, host := range []string{"web.push.apple.com", "fcm.googleapis.com", "updates.push.services.mozilla.com", "wns2-by3p.notify.windows.com"} {
		browser := service.Subscribe(host, key.Public())
		sub := Subscription{browser.Endpoint, browser.P256DH(), browser.Auth()}
		for _, message := range []string{`{"kind":"answer","id":"20261221T000000Z-secret"}`, "x"} {
			if err := sender.Send(context.Background(), key, sub, []byte(message)); err != nil {
				t.Fatalf("%s: %v", host, err)
			}
			if got := browser.Next(); string(got) != message {
				t.Fatalf("%s: the browser read %q", host, got)
			}
		}
	}
	first := service.Requests()[0]
	for _, r := range service.Requests() {
		if len(r.Body) != len(first.Body) {
			t.Fatalf("the length tells messages apart: %d and %d", len(r.Body), len(first.Body))
		}
		if bytes.Contains(r.Body, []byte("secret")) {
			t.Fatal("the message is readable on the way")
		}
	}
}

// A page names the address, so only the push services' are taken, both when
// it subscribes and when a message is sent.
func TestOnlyThePushServicesAreSentTo(t *testing.T) {
	key, err := EnsureKey(filepath.Join(t.TempDir(), "push-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	service := fake.New(t)
	browser := service.Subscribe("fcm.googleapis.com", key.Public())
	good := Subscription{browser.Endpoint, browser.P256DH(), browser.Auth()}
	if err := good.Check(); err != nil {
		t.Fatal(err)
	}
	sender := Sender{Transport: service.Transport()}
	for _, endpoint := range []string{
		"", "nonsense", "http://fcm.googleapis.com/x", "https://127.0.0.1/x", "https://localhost/x", "https://169.254.169.254/latest/meta-data",
		"https://fcm.googleapis.com:8443/x", "https://fcm.googleapis.com@evil.example/x", "https://user:pass@fcm.googleapis.com/x",
		"https://fcm.googleapis.com.evil.example/x", "https://evil-fcm.googleapis.com/x", "https://sub.fcm.googleapis.com/x",
		"https://push.services.mozilla.com/x", "https://.push.services.mozilla.com/x", "https://evilpush.services.mozilla.com/x",
		"https://notify.windows.com.evil.example/x", "https://web.push.apple.com/x#y", "//fcm.googleapis.com/x",
		"https://fcm.googleapis.com/" + strings.Repeat("x", maxEndpoint),
	} {
		sub := Subscription{endpoint, good.P256DH, good.Auth}
		if sub.Check() == nil {
			t.Errorf("%.80s is taken", endpoint)
		}
		if sender.Send(context.Background(), key, sub, []byte("x")) == nil {
			t.Errorf("%.80s is sent to", endpoint)
		}
	}
	for _, sub := range []Subscription{{good.Endpoint, "", good.Auth}, {good.Endpoint, good.P256DH, ""}, {good.Endpoint, good.Auth, good.Auth}, {good.Endpoint, good.P256DH, good.P256DH}} {
		if sub.Check() == nil {
			t.Errorf("%+v is taken", sub)
		}
	}
	if n := len(service.Requests()); n != 0 {
		t.Fatalf("%d requests were made", n)
	}
}

// What a service answers decides what follows: gone is said to be, a
// redirect is not followed, a failure of the service's is tried again, a
// refusal is not, and no error names the address.
func TestTheServicesAnswerDecidesWhatFollows(t *testing.T) {
	key, err := EnsureKey(filepath.Join(t.TempDir(), "push-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name     string
		answers  []int
		requests int
		gone, ok bool
	}{
		{"redirected", []int{307}, 1, false, false},
		{"refused", []int{403}, 1, false, false},
		{"not found", []int{404}, 1, true, false},
		{"gone", []int{410}, 1, true, false},
		{"failed twice", []int{503, 429}, 3, false, true},
		{"failing", []int{500, 500, 500}, 3, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			service := fake.New(t)
			browser := service.Subscribe("web.push.apple.com", key.Public())
			service.Answer(tt.answers...)
			sender := Sender{Transport: service.Transport(), Waits: []time.Duration{time.Millisecond, time.Millisecond}}
			err := sender.Send(context.Background(), key, Subscription{browser.Endpoint, browser.P256DH(), browser.Auth()}, []byte("x"))
			if (err == nil) != tt.ok || errors.Is(err, ErrGone) != tt.gone {
				t.Fatalf("Send: %v", err)
			}
			if n := len(service.Requests()); n != tt.requests {
				t.Fatalf("%d requests, want %d", n, tt.requests)
			}
		})
	}
}

// failing is a network that is down.
type failing struct{}

func (failing) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("network is down")
}

func TestAFailureNeverNamesTheAddress(t *testing.T) {
	key, err := EnsureKey(filepath.Join(t.TempDir(), "push-key.pem"))
	if err != nil {
		t.Fatal(err)
	}
	browser := fake.New(t).Subscribe("web.push.apple.com", key.Public())
	err = Sender{Transport: failing{}, Waits: []time.Duration{}}.Send(context.Background(), key, Subscription{browser.Endpoint, browser.P256DH(), browser.Auth()}, []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "network is down") || strings.Contains(err.Error(), "/send/") {
		t.Fatalf("Send: %v", err)
	}
}

// The key is private to the person, stays the same, and is one key however
// many consoles make it at once.
func TestTheKeyIsMadeOnceAndPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config", "push-key.pem")
	if _, err := LoadKey(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("LoadKey made a key, or failed otherwise: %v", err)
	}
	keys := make([]string, 8)
	var wg sync.WaitGroup
	for i := range keys {
		wg.Go(func() {
			key, err := EnsureKey(path)
			if err != nil {
				t.Error(err)
				return
			}
			keys[i] = key.Public()
		})
	}
	wg.Wait()
	loaded, err := LoadKey(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		if key != loaded.Public() {
			t.Fatalf("two keys were made: %v", keys)
		}
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("%v %v", info, err)
	}
	if left, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".push-key-*")); err != nil || len(left) != 0 {
		t.Fatalf("left behind: %v %v", left, err)
	}
	must.WriteFile(t, path, []byte("not a key"), 0o600)
	if _, err := EnsureKey(path); err == nil {
		t.Fatal("a file that holds no key was replaced or taken")
	}
}
