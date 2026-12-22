package push

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Subscription is what a browser gives for messages to reach it: an address
// at its push service, and the keys that encrypt them for it alone. Whoever
// is given one reads nothing with it, and needs the VAPID key as well to
// send to it.
type Subscription struct {
	Endpoint string `toml:"endpoint" json:"endpoint"`
	P256DH   string `toml:"p256dh" json:"p256dh"`
	Auth     string `toml:"auth" json:"auth"`
}

// services are the push services of the browsers there are: Safari's,
// Chrome's (and those built on it), Firefox's and Edge's. One that starts
// with a dot stands for the names under it.
var services = []string{"web.push.apple.com", "fcm.googleapis.com", ".push.services.mozilla.com", ".notify.windows.com"}

// maxEndpoint bounds an address: those the services give are a few hundred
// bytes.
const maxEndpoint = 2048

// Check refuses a subscription nodwyn would not send to. A page made it, so
// its address is anybody's word: only a known push service's, over https at
// its usual port, is taken, or the daemon would post wherever a page said,
// its own network included. Send checks it again, since a file may have been
// changed since.
func (s Subscription) Check() error {
	if len(s.Endpoint) > maxEndpoint {
		return errors.New("push: the subscription's address is too long")
	}
	u, err := url.Parse(s.Endpoint)
	if err != nil {
		return errors.New("push: the subscription's address cannot be read")
	}
	if u.Scheme != "https" || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") || !service(u.Hostname()) {
		return errors.New("push: the subscription's address is not at a push service nodwyn sends to (Apple's, Google's, Mozilla's or Microsoft's)")
	}
	_, _, err = s.keys()
	return err
}

// service reports whether host is one of services.
func service(host string) bool {
	if strings.HasPrefix(host, ".") {
		return false
	}
	for _, known := range services {
		if host == known || (known[0] == '.' && strings.HasSuffix(host, known)) {
			return true
		}
	}
	return false
}

// ErrGone is a push service's word that a subscription is no more: the
// person turned notices off in the browser, or removed the app.
var ErrGone = errors.New("push: the subscription is gone")

const (
	// subject is the contact a VAPID token names. A push service is told the
	// project, never the person or their host.
	subject = "https://github.com/fclaude/nodwyn"
	// life is how long the push service keeps a message for a browser it
	// cannot reach: a question may wait a day for a phone that is off.
	life = 24 * time.Hour
	// tokenLife is how long a VAPID token is good for; a day at most.
	tokenLife = 12 * time.Hour
	// sendWait bounds one request, and maxAnswer what is read of its answer.
	sendWait  = 10 * time.Second
	maxAnswer = 4 << 10
)

// Sender sends messages. Its zero value sends as the system's proxy settings
// say, and tries a service that fails twice more.
type Sender struct {
	Transport http.RoundTripper // nil is a transport of its own
	Waits     []time.Duration   // before each further try; nil is retryWaits
}

// retryWaits are the waits before a message is sent again after the network
// or the push service failed: a question may wait for hours, so a notice is
// not lost to one dropped connection.
var retryWaits = []time.Duration{2 * time.Second, 10 * time.Second}

var transport = &http.Transport{Proxy: http.ProxyFromEnvironment, IdleConnTimeout: 30 * time.Second}

// Send encrypts message for sub and gives it to its push service, signed
// with key. The error is ErrGone when the subscription is no more. No error
// carries the subscription's address, which is what lets a message be sent.
func (s Sender) Send(ctx context.Context, key Key, sub Subscription, message []byte) error {
	if err := sub.Check(); err != nil {
		return err
	}
	waits := s.Waits
	if waits == nil {
		waits = retryWaits
	}
	for try := 0; ; try++ {
		again, err := s.send(ctx, key, sub, message)
		if err == nil || !again || try == len(waits) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(waits[try]):
		}
	}
}

// send makes one request, and says whether a failure is worth another.
func (s Sender) send(ctx context.Context, key Key, sub Subscription, message []byte) (again bool, err error) {
	body, err := encrypt(message, sub)
	if err != nil {
		return false, err
	}
	token, err := key.token(sub.Endpoint, time.Now())
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, sendWait)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return false, errors.New("push: the subscription's address cannot be read")
	}
	req.Header.Set("Authorization", "vapid t="+token+", k="+key.Public())
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", strconv.Itoa(int(life/time.Second)))
	// Every notice is urgent alike: a phone that saves power still shows it,
	// and the service cannot tell a question from a finished task.
	req.Header.Set("Urgency", "high")
	req.Header.Set("User-Agent", "nodwyn")
	client := http.Client{Transport: s.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if client.Transport == nil {
		client.Transport = transport
	}
	resp, err := client.Do(req)
	if err != nil {
		// The client's own error names the address.
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err
		}
		return true, fmt.Errorf("push: %w", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxAnswer))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return false, nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return false, ErrGone
	}
	return resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500, fmt.Errorf("push: the push service answered %d", resp.StatusCode)
}

// token is the VAPID token for a message to endpoint: a JWT for its origin,
// which names no usual port, signed with the key (ES256).
func (k Key) token(endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", errors.New("push: the subscription's address cannot be read")
	}
	claims, err := json.Marshal(map[string]any{"aud": "https://" + u.Hostname(), "exp": now.Add(tokenLife).Unix(), "sub": subject})
	if err != nil {
		return "", err
	}
	text := base64.RawURLEncoding.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(text))
	r, s, err := ecdsa.Sign(rand.Reader, k.private, digest[:])
	if err != nil {
		return "", err
	}
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return text + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}
