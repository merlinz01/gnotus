package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/merlinz01/gnotus/internal/config"
)

// Test that the client address is taken from the connection, or from the
// address the proxy added to X-Forwarded-For, never from addresses the
// client could have sent.
func TestClientIP(t *testing.T) {
	tests := []struct {
		name    string
		trust   bool
		headers []string
		want    string
	}{
		{"no proxy", false, nil, "192.0.2.1"},
		{"untrusted header", false, []string{"203.0.113.5"}, "192.0.2.1"},
		{"trusted header", true, []string{"203.0.113.5"}, "203.0.113.5"},
		{"trusted without header", true, nil, "192.0.2.1"},
		{"spoofed first address", true, []string{"198.51.100.9, 203.0.113.5"}, "203.0.113.5"},
		{"several headers", true, []string{"198.51.100.9", "203.0.113.5"}, "203.0.113.5"},
		{"empty last address", true, []string{"198.51.100.9, "}, "192.0.2.1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newTestEnv(t, func(s *config.Settings) { s.TrustProxyHeaders = tt.trust })
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "192.0.2.1:1234"
			for _, h := range tt.headers {
				r.Header.Add("X-Forwarded-For", h)
			}
			if got := env.srv.clientIP(r); got != tt.want {
				t.Fatalf("clientIP is %q, want %q", got, tt.want)
			}
		})
	}
}

// Test that a client can't get around the rate limit by sending
// a different X-Forwarded-For address with each request.
func TestRateLimitIgnoresSpoofedForwardedFor(t *testing.T) {
	for _, trust := range []bool{false, true} {
		env := rateLimitEnv(t, func(s *config.Settings) { s.TrustProxyHeaders = trust })
		for i := range 4 {
			r := httptest.NewRequest("POST", "/api/auth/login", nil)
			r.RemoteAddr = "192.0.2.1:1234"
			r.Header.Set("X-Forwarded-For", "198.51.100."+strconv.Itoa(i+1)+", 203.0.113.5")
			w := httptest.NewRecorder()
			env.srv.ServeHTTP(w, r)
			if i == 3 && w.Code != http.StatusTooManyRequests {
				t.Fatalf("trust=%v: request %d got status %d, want 429", trust, i+1, w.Code)
			}
		}
	}
}
