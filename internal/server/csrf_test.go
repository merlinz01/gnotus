package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/config"
)

func TestCSRFProtectedEndpoint(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	c.post("/api/docs", map[string]any{
		"title":     "Test Document",
		"slug":      "test-document",
		"parent_id": home.ID,
	}).expectStatus(http.StatusCreated)
}

func TestCSRFProtectedEndpointInvalidToken(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	c.headers.Set(csrfHeader, "invalid_token")
	resp := c.post("/api/docs", map[string]any{
		"title":   "Test Document",
		"content": "This is a test.",
		"slug":    "test-document",
	}).expectStatus(http.StatusForbidden)
	if obj := resp.Object(); len(obj) != 1 || obj["detail"] != "CSRF token is missing or invalid" {
		t.Fatalf("unexpected body %s", resp.Body)
	}
}

// csrfSetCookie joins the Set-Cookie headers like httpx's headers.get.
func csrfSetCookie(resp *testResponse) string {
	return strings.Join(resp.Header.Values("Set-Cookie"), ", ")
}

func TestCSRFCookieSetOnPagesAndAPI(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	for _, path := range []string{"/_login", "/api/auth/user"} {
		c.clearCookies()
		resp := c.get(path)
		if !strings.Contains(csrfSetCookie(resp), "csrftoken=") {
			t.Fatalf("%s: no CSRF cookie set: %q", path, csrfSetCookie(resp))
		}
	}
}

func TestCSRFCookieSecure(t *testing.T) {
	for _, httpsOnly := range []bool{true, false} {
		env := newTestEnv(t, func(s *config.Settings) { s.SessionHTTPSOnly = httpsOnly })
		c := env.client()
		c.clearCookies()
		cookie := csrfSetCookie(c.get("/_login"))
		if !strings.Contains(cookie, "csrftoken=") || strings.HasSuffix(cookie, "; Secure") != httpsOnly {
			t.Fatalf("HTTPS only %v: CSRF cookie %q", httpsOnly, cookie)
		}
	}
}

func TestCSRFCookieNotSet(t *testing.T) {
	for _, tc := range []struct {
		path    string
		headers map[string]string
	}{
		{"/_static/app.js", map[string]string{"sec-fetch-dest": "script"}},
		{"/_static/gnotus.css", map[string]string{"sec-fetch-dest": "style"}},
		{"/api/icon", map[string]string{"sec-fetch-dest": "image"}},
		{"/?embed=1", nil},
	} {
		t.Run(tc.path, func(t *testing.T) {
			env := newTestEnv(t)
			c := env.client()
			c.clearCookies()
			var opts []reqOpt
			for k, v := range tc.headers {
				opts = append(opts, withHeader(k, v))
			}
			resp := c.get(tc.path, opts...)
			if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
				t.Fatalf("status %d: %s", resp.StatusCode, resp.Body)
			}
			if strings.Contains(csrfSetCookie(resp), "csrftoken=") {
				t.Fatalf("CSRF cookie set: %q", csrfSetCookie(resp))
			}
		})
	}
}
