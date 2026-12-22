package push

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// recordSize is the record size a message names (RFC 8188). A message is
// one record, and never near it.
const recordSize = 4096

// paddedSize is the length every message is padded to before it is
// encrypted, so that its length does not tell the push service one kind of
// notice from another.
const paddedSize = 256

// decode reads base64url as browsers and people write it, padded or not.
func decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

// encrypt is message for the browser that holds sub, with a key and a salt
// of its own (RFC 8291, aes128gcm).
func encrypt(message []byte, sub Subscription) ([]byte, error) {
	sender, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return seal(message, sub, sender, salt, paddedSize)
}

// seal is encrypt with the sender's key and the salt given, and the message
// padded to size bytes when it is shorter.
func seal(message []byte, sub Subscription, sender *ecdh.PrivateKey, salt []byte, size int) ([]byte, error) {
	receiver, auth, err := sub.keys()
	if err != nil {
		return nil, err
	}
	shared, err := sender.ECDH(receiver)
	if err != nil {
		return nil, err
	}
	from := sender.PublicKey().Bytes()
	info := "WebPush: info\x00" + string(receiver.Bytes()) + string(from)
	secret, err := hkdf.Key(sha256.New, shared, auth, info, 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, secret, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// The record: the message, the mark of the last record, and zeros.
	record := append(append([]byte{}, message...), 2)
	if short := size - len(message); short > 0 {
		record = append(record, make([]byte, short)...)
	}
	if len(record)+gcm.Overhead() > recordSize {
		return nil, errors.New("push: the message is too long")
	}
	// The header: the salt, the record size and the sender's public key.
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(from)))
	out = append(out, from...)
	return gcm.Seal(out, nonce, record, nil), nil
}

// keys are the browser's public key and its authentication secret.
func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	raw, err := decode(s.P256DH)
	if err != nil {
		return nil, nil, fmt.Errorf("push: the browser's key: %w", err)
	}
	key, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("push: the browser's key: %w", err)
	}
	auth, err := decode(s.Auth)
	if err != nil || len(auth) != 16 {
		return nil, nil, errors.New("push: the browser's authentication secret is not 16 bytes")
	}
	return key, auth, nil
}
