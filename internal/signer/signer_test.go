package signer

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

// Values made with itsdangerous
const (
	pySession = "eyJ1c2VyX2lkIjogNX0=.ZVPxAA.u6AAF8ZrFdWPFUPZO9aO5t6tUYQ"
	pyCSRF    = "ImFiYyI.E7IiVJYmp4--asUlHm9c45ovA1Q"
)

func TestTimestampSignerMatchesItsdangerous(t *testing.T) {
	s := New("secret", "itsdangerous.Signer")
	value := base64.StdEncoding.EncodeToString([]byte(`{"user_id": 5}`))
	signedAt := time.Unix(1700000000, 0)
	if got := s.SignTimestamped(value, signedAt); got != pySession {
		t.Fatalf("got %q, want %q", got, pySession)
	}
	got, err := s.UnsignTimestamped(pySession, time.Hour, signedAt.Add(time.Minute))
	if err != nil || got != value {
		t.Fatalf("unsign: %q, %v", got, err)
	}
	if _, err := s.UnsignTimestamped(pySession, time.Hour, signedAt.Add(2*time.Hour)); err == nil {
		t.Fatal("expired value was accepted")
	}
	if _, err := New("other", "itsdangerous.Signer").UnsignTimestamped(pySession, 0, signedAt); err == nil {
		t.Fatal("value signed with another key was accepted")
	}
}

func TestSerializerMatchesItsdangerous(t *testing.T) {
	s := New("secret", "csrftoken")
	got, err := s.Dumps("abc")
	if err != nil || got != pyCSRF {
		t.Fatalf("got %q, %v, want %q", got, err, pyCSRF)
	}
	var value string
	if err := s.Loads(pyCSRF, &value); err != nil || value != "abc" {
		t.Fatalf("loads: %q, %v", value, err)
	}
	if err := s.Loads(pyCSRF+"x", &value); err == nil {
		t.Fatal("tampered value was accepted")
	}
}

// Test that values itsdangerous compressed with zlib, as it does when that's
// shorter, can be loaded.
func TestLoadsCompressed(t *testing.T) {
	// URLSafeSerializer("secret", salt="csrftoken").dumps({"token": "a" * 200})
	const pyCompressed = ".eJyrVirJz07NU7JSShwmQKkWAPw5T6Q.QRCj25zUhPo1vwPhpzEx6FTkQ-U"
	s := New("secret", "csrftoken")
	var value struct{ Token string }
	if err := s.Loads(pyCompressed, &value); err != nil || value.Token != strings.Repeat("a", 200) {
		t.Fatalf("loads: %q, %v", value.Token, err)
	}
}

// Test that values with a valid signature but a payload that can't be
// decoded are refused rather than loaded partly.
func TestLoadsInvalidPayload(t *testing.T) {
	s := New("secret", "csrftoken")
	for name, payload := range map[string]string{
		"bad base64":     "!!!",
		"bad JSON":       b64encode([]byte("{not json")),
		"bad zlib":       "." + b64encode([]byte("not zlib")),
		"truncated zlib": ".eJyrVirJz07NU7JSShwmQKkW",
	} {
		var value any
		if err := s.Loads(s.Sign(payload), &value); err != ErrBadSignature {
			t.Errorf("%s: %v, %v", name, value, err)
		}
	}
}
