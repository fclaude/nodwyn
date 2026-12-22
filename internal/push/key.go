// Package push sends Web Push notices (RFC 8030) to the browsers a person
// turned them on in (ADR 52, amended 2026-12-21): the encryption of a
// message (RFC 8291), the signature that says which server sends it (VAPID,
// RFC 8292), and the few push services a message may go to. It knows
// nothing of tasks or devices.
package push

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Key is the server's VAPID key: a browser subscribes to messages signed
// with it alone.
type Key struct{ private *ecdsa.PrivateKey }

// Public is the key as a browser takes it (applicationServerKey) and as a
// request names it: the uncompressed point, base64url.
func (k Key) Public() string {
	raw, err := k.private.PublicKey.Bytes()
	if err != nil {
		return "" // not a P-256 key, which LoadKey refuses
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

// LoadKey reads the key kept in path.
func LoadKey(path string) (Key, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Key{}, err
	}
	block, _ := pem.Decode(raw)
	if block == nil {
		return Key{}, fmt.Errorf("%s holds no PEM key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return Key{}, fmt.Errorf("%s: %w", path, err)
	}
	private, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || private.Curve != elliptic.P256() {
		return Key{}, fmt.Errorf("%s holds no P-256 key", path)
	}
	return Key{private}, nil
}

// EnsureKey reads the key kept in path, making it first when there is none.
// Two consoles may make it at once: the file appears whole or not at all, and
// the second to finish uses the first one's.
func EnsureKey(path string) (Key, error) {
	key, err := LoadKey(path)
	if !errors.Is(err, os.ErrNotExist) {
		return key, err
	}
	private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Key{}, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return Key{}, err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Key{}, err
	}
	// CreateTemp makes the file 0600.
	tmp, err := os.CreateTemp(dir, ".push-key-*")
	if err != nil {
		return Key{}, err
	}
	defer os.Remove(tmp.Name())
	werr := pem.Encode(tmp, &pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := errors.Join(werr, tmp.Close()); err != nil {
		return Key{}, err
	}
	if err := os.Link(tmp.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return Key{}, err
	}
	return LoadKey(path)
}
