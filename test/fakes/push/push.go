// Package push is a fake push service (Apple's, Google's, Mozilla's or
// Microsoft's) and the browsers subscribed to it, for tests. The service
// takes a message as the real ones do: over https, with a TTL, encrypted
// (RFC 8291) and signed with the VAPID key the browser subscribed with (RFC
// 8292), and refuses anything else with the status they use. A browser reads
// what was sent to it with its own keys, by RFC 8291 and not with nodwyn's
// code.
package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// Request is one message the service was sent, accepted or not.
type Request struct {
	Host   string
	Path   string
	Header http.Header
	Body   []byte
	Status int // what the service answered
}

// Service is the fake. Every host name reaches it (Transport).
type Service struct {
	*httptest.Server
	t        testing.TB
	mu       sync.Mutex
	browsers map[string]*Browser // by path
	answers  []int               // statuses to answer first, before any check
	requests []Request
}

// New starts a fake, which stops with the test.
func New(t testing.TB) *Service {
	s := &Service{t: t, browsers: map[string]*Browser{}}
	s.Server = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

// Transport reaches the fake whatever host a request names, so that a test
// sends to a push service's real name and nothing leaves the computer.
func (s *Service) Transport() http.RoundTripper {
	trust := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, network, s.Listener.Addr().String())
		},
		// The name httptest's certificate is for.
		TLSClientConfig: &tls.Config{RootCAs: trust, ServerName: "example.com", MinVersion: tls.VersionTLS12},
	}
	s.t.Cleanup(transport.CloseIdleConnections)
	return transport
}

// Answer has the next requests answered with statuses, one each.
func (s *Service) Answer(statuses ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers = append(s.answers, statuses...)
}

// Requests are the messages sent so far.
func (s *Service) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.requests...)
}

// Browser is a browser subscribed to the service.
type Browser struct {
	t        testing.TB
	key      *ecdh.PrivateKey
	auth     []byte
	server   string // the VAPID key it subscribed with
	Endpoint string
	mu       sync.Mutex
	messages chan []byte
	gone     bool
}

// Subscribe is what a browser's pushManager.subscribe does with the server's
// public key: it gives an address at host, the push service of that browser.
func (s *Service) Subscribe(host, serverKey string) *Browser {
	s.t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		s.t.Fatal(err)
	}
	auth := make([]byte, 16)
	if _, err := rand.Read(auth); err != nil {
		s.t.Fatal(err)
	}
	path := "/send/" + rand.Text()
	b := &Browser{t: s.t, key: key, auth: auth, server: serverKey, Endpoint: "https://" + host + path, messages: make(chan []byte, 32)}
	s.mu.Lock()
	s.browsers[path] = b
	s.mu.Unlock()
	return b
}

// P256DH and Auth are the subscription's keys as a page reads them.
func (b *Browser) P256DH() string {
	return base64.RawURLEncoding.EncodeToString(b.key.PublicKey().Bytes())
}
func (b *Browser) Auth() string { return base64.RawURLEncoding.EncodeToString(b.auth) }

// Remove ends the subscription, as turning notices off in the browser's own
// settings does: the service answers 410 from then on.
func (b *Browser) Remove() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gone = true
}

// Next is the next message the browser was sent, decrypted.
func (b *Browser) Next() []byte {
	b.t.Helper()
	select {
	case m := <-b.messages:
		return m
	case <-time.After(5 * time.Second):
		b.t.Fatal("the browser was sent no message")
		return nil
	}
}

// Quiet fails the test if the browser is sent a message within a moment.
func (b *Browser) Quiet(why string) {
	b.t.Helper()
	select {
	case m := <-b.messages:
		b.t.Fatalf("the browser was sent %s %s", m, why)
	case <-time.After(300 * time.Millisecond):
	}
}

func (s *Service) serve(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 8<<10))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	browser := s.browsers[r.URL.Path]
	status := 0
	if len(s.answers) > 0 {
		status, s.answers = s.answers[0], s.answers[1:]
	}
	s.mu.Unlock()
	var message []byte
	why := ""
	if status == 0 {
		status, message, why = browser.accept(r, body)
	}
	s.mu.Lock()
	s.requests = append(s.requests, Request{Host: r.Host, Path: r.URL.Path, Header: r.Header.Clone(), Body: body, Status: status})
	s.mu.Unlock()
	if status == http.StatusCreated {
		browser.messages <- message
	}
	if status >= 300 && status < 400 {
		w.Header().Set("Location", "https://"+r.Host+"/elsewhere")
	}
	http.Error(w, why, status)
}

// accept checks a message as a push service does, and reads it as the
// browser would: a service cannot, and would take one the browser drops.
func (b *Browser) accept(r *http.Request, body []byte) (int, []byte, string) {
	if b == nil {
		return http.StatusNotFound, nil, "no such subscription"
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.gone {
		return http.StatusGone, nil, "the subscription has ended"
	}
	if r.Method != http.MethodPost || r.Header.Get("TTL") == "" || r.Header.Get("Content-Encoding") != "aes128gcm" {
		return http.StatusBadRequest, nil, "a POST with a TTL and Content-Encoding: aes128gcm is needed"
	}
	if err := b.signed(r); err != nil {
		return http.StatusForbidden, nil, err.Error()
	}
	message, err := b.decrypt(body)
	if err != nil {
		return http.StatusBadRequest, nil, err.Error()
	}
	return http.StatusCreated, message, ""
}

var vapid = regexp.MustCompile(`^vapid t=([\w-]+\.[\w-]+)\.([\w-]+), k=([\w-]+)$`)

// signed checks the request's VAPID token (RFC 8292).
func (b *Browser) signed(r *http.Request) error {
	m := vapid.FindStringSubmatch(r.Header.Get("Authorization"))
	if m == nil {
		return fmt.Errorf("no VAPID token")
	}
	if m[3] != b.server {
		return fmt.Errorf("signed with a key this browser did not subscribe with")
	}
	point, err := base64.RawURLEncoding.DecodeString(m[3])
	if err != nil {
		return err
	}
	key, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		return err
	}
	signature, err := base64.RawURLEncoding.DecodeString(m[2])
	if err != nil || len(signature) != 64 {
		return fmt.Errorf("the token's signature is not 64 bytes")
	}
	digest := sha256.Sum256([]byte(m[1]))
	if !ecdsa.Verify(key, digest[:], new(big.Int).SetBytes(signature[:32]), new(big.Int).SetBytes(signature[32:])) {
		return fmt.Errorf("the token's signature is wrong")
	}
	_, payload, _ := strings.Cut(m[1], ".")
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return err
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}
	if err := json.Unmarshal(raw, &claims); err != nil {
		return err
	}
	left := time.Until(time.Unix(claims.Exp, 0))
	if claims.Aud != "https://"+r.Host || left <= 0 || left > 24*time.Hour || !strings.HasPrefix(claims.Sub, "https://") {
		return fmt.Errorf("the token's claims are wrong: %s", raw)
	}
	return nil
}

// decrypt reads an aes128gcm message of one record (RFC 8291 §4).
func (b *Browser) decrypt(body []byte) ([]byte, error) {
	const header = 16 + 4 + 1 + 65
	if len(body) < header || body[20] != 65 {
		return nil, fmt.Errorf("the message has no aes128gcm header")
	}
	salt, size, from := body[:16], binary.BigEndian.Uint32(body[16:20]), body[21:header]
	if len(body)-header > int(size) {
		return nil, fmt.Errorf("the message is more than one record")
	}
	sender, err := ecdh.P256().NewPublicKey(from)
	if err != nil {
		return nil, err
	}
	shared, err := b.key.ECDH(sender)
	if err != nil {
		return nil, err
	}
	derive := func(secret, salt []byte, info string, n int) []byte {
		key, err := hkdf.Key(sha256.New, secret, salt, info, n)
		if err != nil {
			panic(err) // a length SHA-256 can always give
		}
		return key
	}
	secret := derive(shared, b.auth, "WebPush: info\x00"+string(b.key.PublicKey().Bytes())+string(from), 32)
	block, err := aes.NewCipher(derive(secret, salt, "Content-Encoding: aes128gcm\x00", 16))
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	record, err := gcm.Open(nil, derive(secret, salt, "Content-Encoding: nonce\x00", 12), body[header:], nil)
	if err != nil {
		return nil, err
	}
	text := strings.TrimRight(string(record), "\x00")
	if !strings.HasSuffix(text, "\x02") {
		return nil, fmt.Errorf("the record is not marked the last")
	}
	return []byte(text[:len(text)-1]), nil
}
