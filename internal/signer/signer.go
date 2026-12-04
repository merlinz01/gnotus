// Package signer signs values compatibly with Python's itsdangerous,
// so that sessions and CSRF tokens made by the earlier Python version of
// Gnotus stay valid.
package signer

import (
	"bytes"
	"compress/zlib"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

// ErrBadSignature is returned for values that weren't signed with the key,
// or have expired.
var ErrBadSignature = errors.New("bad signature")

const sep = "."

// Signer signs values with HMAC-SHA1, deriving the key from the secret and
// salt like itsdangerous's "django-concat" key derivation.
type Signer struct {
	key []byte
}

// New creates a signer. itsdangerous's default salt is "itsdangerous.Signer".
func New(secret, salt string) *Signer {
	h := sha1.New()
	h.Write([]byte(salt))
	h.Write([]byte("signer"))
	h.Write([]byte(secret))
	return &Signer{key: h.Sum(nil)}
}

func b64encode(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

func b64decode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
}

func (s *Signer) signature(value string) string {
	mac := hmac.New(sha1.New, s.key)
	mac.Write([]byte(value))
	return b64encode(mac.Sum(nil))
}

// Sign appends the signature to the value.
func (s *Signer) Sign(value string) string {
	return value + sep + s.signature(value)
}

// Unsign checks the signature of a signed value and returns the value.
func (s *Signer) Unsign(signed string) (string, error) {
	i := strings.LastIndex(signed, sep)
	if i < 0 {
		return "", ErrBadSignature
	}
	value, sig := signed[:i], signed[i+1:]
	if subtle.ConstantTimeCompare([]byte(sig), []byte(s.signature(value))) != 1 {
		return "", ErrBadSignature
	}
	return value, nil
}

// SignTimestamped signs the value with the time, like itsdangerous's TimestampSigner.
func (s *Signer) SignTimestamped(value string, now time.Time) string {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(now.Unix()))
	ts := b64encode(bytes.TrimLeft(buf[:], "\x00"))
	return s.Sign(value + sep + ts)
}

// UnsignTimestamped checks a value signed with SignTimestamped, which must
// have been signed at most maxAge ago, unless maxAge is zero.
func (s *Signer) UnsignTimestamped(signed string, maxAge time.Duration, now time.Time) (string, error) {
	value, err := s.Unsign(signed)
	if err != nil {
		return "", err
	}
	i := strings.LastIndex(value, sep)
	if i < 0 {
		return "", ErrBadSignature
	}
	value, ts := value[:i], value[i+1:]
	tsBytes, err := b64decode(ts)
	if err != nil || len(tsBytes) > 8 {
		return "", ErrBadSignature
	}
	var buf [8]byte
	copy(buf[8-len(tsBytes):], tsBytes)
	signedAt := time.Unix(int64(binary.BigEndian.Uint64(buf[:])), 0)
	if maxAge > 0 {
		age := now.Sub(signedAt)
		if age > maxAge || age < -time.Second {
			return "", ErrBadSignature
		}
	}
	return value, nil
}

// Dumps serializes the object as compact JSON and signs it, like
// itsdangerous's URLSafeSerializer.
func (s *Signer) Dumps(obj any) (string, error) {
	data, err := json.Marshal(obj)
	if err != nil {
		return "", err
	}
	return s.Sign(b64encode(data)), nil
}

// Loads checks a value made with Dumps and deserializes it into obj.
func (s *Signer) Loads(signed string, obj any) error {
	payload, err := s.Unsign(signed)
	if err != nil {
		return err
	}
	compressed := strings.HasPrefix(payload, ".")
	data, err := b64decode(strings.TrimPrefix(payload, "."))
	if err != nil {
		return ErrBadSignature
	}
	if compressed {
		r, err := zlib.NewReader(bytes.NewReader(data))
		if err != nil {
			return ErrBadSignature
		}
		data, err = io.ReadAll(io.LimitReader(r, 1<<20))
		if err != nil {
			return ErrBadSignature
		}
	}
	if err := json.Unmarshal(data, obj); err != nil {
		return ErrBadSignature
	}
	return nil
}
