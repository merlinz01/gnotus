package server

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
)

// rateLimitEnv starts a server with a small rate limit.
func rateLimitEnv(t *testing.T, configure ...func(*config.Settings)) *testEnv {
	t.Helper()
	return newTestEnv(t, append([]func(*config.Settings){func(s *config.Settings) {
		s.RateLimitRequests = 3
		s.RateLimitWindow = 60
	}}, configure...)...)
}

func TestRateLimitBlocksExcessRequests(t *testing.T) {
	env := rateLimitEnv(t)
	c := env.client()
	for range 3 {
		if resp := c.post("/api/auth/login", map[string]any{}); resp.StatusCode == http.StatusTooManyRequests {
			t.Fatal("rate limited too early")
		}
	}
	resp := c.post("/api/auth/login", map[string]any{}).expectStatus(http.StatusTooManyRequests)
	retryAfter, err := strconv.Atoi(resp.Header.Get("Retry-After"))
	if err != nil || retryAfter < 1 || retryAfter > 60 {
		t.Fatalf("Retry-After is %q", resp.Header.Get("Retry-After"))
	}
	if v := resp.Header.Get("X-Frame-Options"); v != "DENY" {
		t.Fatalf("X-Frame-Options is %q", v)
	}
}

func TestRateLimitIgnoresGetAndExemptPaths(t *testing.T) {
	env := rateLimitEnv(t)
	c := env.client()
	for range 5 {
		c.get("/api/config")
		c.post("/api/auth/logout", nil)
		c.post("/api/docs/preview", map[string]any{"markdown": ""})
	}
	if resp := c.post("/api/auth/login", map[string]any{}); resp.StatusCode == http.StatusTooManyRequests {
		t.Fatal("rate limited")
	}
}

func TestRateLimitWindowExpires(t *testing.T) {
	env := rateLimitEnv(t)
	c := env.client()
	for range 3 {
		c.post("/api/auth/login", map[string]any{})
	}
	// Move the counted requests out of the window
	rl := env.srv.RateLimiter
	rl.mu.Lock()
	for _, hits := range rl.hits {
		for i := range hits {
			hits[i] = hits[i].Add(-61 * time.Second)
		}
	}
	rl.mu.Unlock()
	if resp := c.post("/api/auth/login", map[string]any{}); resp.StatusCode == http.StatusTooManyRequests {
		t.Fatal("rate limited")
	}
	if n := rl.Count(); n != 1 {
		t.Fatalf("%d hits counted, want 1", n)
	}
}

func TestRateLimitForgetsIdleClients(t *testing.T) {
	rl := newRateLimiter()
	longAgo := time.Now().Add(-120 * time.Second)
	rl.hits["192.0.2.1"] = []time.Time{longAgo}
	rl.lastPrune = longAgo
	if retry := rl.Hit("192.0.2.2", 3, 60*time.Second); retry != 0 {
		t.Fatalf("Hit returned %d", retry)
	}
	if len(rl.hits) != 1 || rl.hits["192.0.2.2"] == nil {
		t.Fatalf("unexpected clients %v", rl.hits)
	}
}

func TestRateLimitDisabled(t *testing.T) {
	env := rateLimitEnv(t, func(s *config.Settings) { s.RateLimitRequests = 0 })
	c := env.client()
	for range 5 {
		if resp := c.post("/api/auth/login", map[string]any{}); resp.StatusCode == http.StatusTooManyRequests {
			t.Fatal("rate limited")
		}
	}
}
