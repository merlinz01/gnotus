package server

import (
	"net/http"
	"testing"
)

func TestHealth(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().get("/_health").expectStatus(http.StatusOK)
	if resp.Text() != "ok\n" {
		t.Fatalf("body is %q", resp.Text())
	}
	if v := resp.Header.Get("Cache-Control"); v != "no-store" {
		t.Fatalf("Cache-Control is %q", v)
	}
}

func TestHealthWithoutDatabase(t *testing.T) {
	env := newTestEnv(t)
	env.db.Close()
	env.client().get("/_health").expectStatus(http.StatusServiceUnavailable)
}
