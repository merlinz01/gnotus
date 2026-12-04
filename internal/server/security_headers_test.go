package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/store"
)

func securityHeadersCheck(t *testing.T, resp *testResponse) {
	t.Helper()
	for name, value := range SecurityHeaders {
		if got := resp.Header.Get(name); got != value {
			t.Fatalf("header %s is %q, want %q", name, got, value)
		}
	}
}

func TestSecurityHeadersOnStaticFile(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().get("/_static/app.js").expectStatus(http.StatusOK)
	securityHeadersCheck(t, resp)
}

func TestSecurityHeadersOnAPIError(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().get("/api/does-not-exist").expectStatus(http.StatusNotFound)
	securityHeadersCheck(t, resp)
}

// securityHeadersGuide creates the home page and a public guide under it.
func securityHeadersGuide(env *testEnv) *store.Doc {
	home := env.createHome()
	return env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Guide", Slug: "guide", Public: true})
}

func TestFrameAncestors(t *testing.T) {
	env := newTestEnv(t, func(s *config.Settings) {
		s.FrameAncestors = []string{"https://example.com"}
	})
	guide := securityHeadersGuide(env)
	c := env.client()
	for _, path := range []string{"/?embed=1", "/guide?embed=1", "/missing?embed=1"} {
		resp := c.get(path)
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "frame-ancestors 'self' https://example.com;") {
			t.Fatalf("%s: CSP %q", path, csp)
		}
		if _, ok := resp.Header["X-Frame-Options"]; ok {
			t.Fatalf("%s: X-Frame-Options set", path)
		}
	}
	// The full pages, shared links and the app's other pages still can't be framed
	if err := env.db.CreateShareLink(t.Context(), &store.ShareLink{Token: "abc", DocID: guide.ID}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/",
		"/guide",
		"/guide?embed=0",
		"/_share/abc?embed=1",
		"/_login?embed=1",
		"/_admin?embed=1",
		"/_new?embed=1",
		"/_static/app.js?embed=1",
		"/api/config?embed=1",
	} {
		resp := c.get(path, noRedirect)
		if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
			t.Fatalf("%s: X-Frame-Options %q", path, got)
		}
		if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Fatalf("%s: CSP %q", path, csp)
		}
	}
}

func TestFrameAncestorsDefault(t *testing.T) {
	env := newTestEnv(t)
	securityHeadersGuide(env)
	resp := env.client().get("/guide?embed=1")
	if got := resp.Header.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options %q", got)
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP %q", csp)
	}
}

func TestFrameAncestorsValidation(t *testing.T) {
	for _, source := range []string{"https://a.com; script-src *", "https://a.com https://b.com", "'self'"} {
		t.Run(source, func(t *testing.T) {
			s := config.Defaults()
			s.FrameAncestors = []string{source}
			if err := s.Validate(); err == nil {
				t.Fatalf("frame ancestor %q accepted", source)
			}
		})
	}
}
