package server

import (
	"net/http"
	"testing"

	"github.com/merlinz01/gnotus/internal/config"
)

// corsCheck checks the CORS headers of a simple request and a preflight
// request from the origin.
func corsCheck(t *testing.T, env *testEnv, origin, wantOrigin, wantCredentials string) {
	t.Helper()
	c := env.client()
	simple := c.get("/api/icon", withHeader("Origin", origin))
	preflight := c.do(http.MethodOptions, "/api/docs/search", nil, withHeader("Origin", origin),
		withHeader("Access-Control-Request-Method", "POST"))
	for name, resp := range map[string]*testResponse{"simple": simple, "preflight": preflight} {
		if got := resp.Header.Get("Access-Control-Allow-Origin"); got != wantOrigin {
			t.Errorf("%s request from %s: Access-Control-Allow-Origin %q, want %q", name, origin, got, wantOrigin)
		}
		if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != wantCredentials {
			t.Errorf("%s request from %s: Access-Control-Allow-Credentials %q, want %q",
				name, origin, got, wantCredentials)
		}
	}
}

func TestCORSListedOrigin(t *testing.T) {
	env := newTestEnv(t, func(s *config.Settings) { s.CORSOrigins = []string{"https://a.example"} })
	corsCheck(t, env, "https://a.example", "https://a.example", "true")
	corsCheck(t, env, "https://b.example", "", "")
}

func TestCORSAnyOriginWithoutCredentials(t *testing.T) {
	env := newTestEnv(t, func(s *config.Settings) { s.CORSOrigins = []string{"*", "https://a.example"} })
	// Listed origins still get credentials; others only anonymous access
	corsCheck(t, env, "https://a.example", "https://a.example", "true")
	corsCheck(t, env, "https://b.example", "*", "")
}

func TestCORSDisabled(t *testing.T) {
	env := newTestEnv(t)
	corsCheck(t, env, "https://a.example", "", "")
	resp := env.client().do(http.MethodOptions, "/api/docs/search", nil, withHeader("Origin", "https://a.example"),
		withHeader("Access-Control-Request-Method", "POST"))
	resp.expectStatus(http.StatusBadRequest)
}
