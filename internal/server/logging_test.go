package server

import (
	"net/url"
	"testing"
)

// Test that share link tokens are left out of the logs.
func TestLogURI(t *testing.T) {
	for uri, want := range map[string]string{
		"/guide?embed=1":         "/guide?embed=1",
		"/_share/abc123":         "/_share/REDACTED",
		"/_share/abc123?embed=1": "/_share/REDACTED?embed=1",
		"/_share/":               "/_share/",
		"/api/uploads/1/download?share_token=abc&download=false": "/api/uploads/1/download?download=false&share_token=REDACTED",
		"/api/uploads/1/download?download=false":                 "/api/uploads/1/download?download=false",
		"/caf%C3%A9?q=a%20b":                                     "/caf%C3%A9?q=a%20b",
	} {
		u, err := url.ParseRequestURI(uri)
		if err != nil {
			t.Fatal(err)
		}
		if got := logURI(u); got != want {
			t.Errorf("logURI(%q) = %q, want %q", uri, got, want)
		}
	}
}
