package signer

import (
	"encoding/base64"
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
