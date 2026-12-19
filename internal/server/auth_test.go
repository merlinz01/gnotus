package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

func TestAuthUser(t *testing.T) {
	env := newTestEnv(t)
	user := env.createUser("user", "user_password", store.RoleUser)
	resp := env.client().loginAs(user).get("/api/auth/user").expectStatus(http.StatusOK)
	data := resp.Object()
	if data["id"] != float64(user.ID) || data["username"] != "user" {
		t.Fatalf("unexpected user %v", data)
	}
}

func TestAuthLogin(t *testing.T) {
	env := newTestEnv(t)
	user := env.createUser("user", "user_password", store.RoleUser)
	c := env.client()
	resp := c.post("/api/auth/login", map[string]any{"username": "user", "password": "user_password"})
	resp.expectStatus(http.StatusOK)
	got := resp.Object()["user"].(map[string]any)
	if got["id"] != float64(user.ID) || got["username"] != "user" {
		t.Fatalf("unexpected user %v", got)
	}
	if c.cookie(testSessionCookie) == "" {
		t.Fatal("no session cookie")
	}
	// The session works
	c.get("/api/auth/user").expectStatus(http.StatusOK)
}

func TestAuthLoginInvalid(t *testing.T) {
	env := newTestEnv(t)
	env.createUser("user", "user_password", store.RoleUser)
	inactive := env.createUser("inactive", "admin_password", store.RoleAdmin)
	inactive.IsActive = false
	if err := env.db.SaveUser(t.Context(), inactive); err != nil {
		t.Fatal(err)
	}
	for _, creds := range []map[string]any{
		{"username": "invalid_user", "password": "user_password"},
		{"username": "user", "password": "wrong_password"},
		{"username": "inactive", "password": "admin_password"},
	} {
		c := env.client()
		resp := c.post("/api/auth/login", creds).expectStatus(http.StatusUnauthorized)
		if resp.Detail() != "Invalid credentials" {
			t.Fatalf("unexpected detail %v", resp.Detail())
		}
		if c.cookie(testSessionCookie) != "" {
			t.Fatal("session cookie set")
		}
	}
}

func TestAuthLogout(t *testing.T) {
	env := newTestEnv(t)
	user := env.createUser("user", "user_password", store.RoleUser)
	c := env.client().loginAs(user)
	resp := c.post("/api/auth/logout", nil).expectStatus(http.StatusNoContent)
	cookies := resp.Header.Values("Set-Cookie")
	if len(cookies) != 2 || !strings.HasPrefix(cookies[0], `csrftoken="";`) ||
		!strings.HasPrefix(cookies[1], testSessionCookie+"=null;") {
		t.Fatalf("unexpected cookies %q", cookies)
	}
	c.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
}

func TestProtectedEndpointUnauthenticated(t *testing.T) {
	env := newTestEnv(t)
	resp := env.client().get("/api/auth/user").expectStatus(http.StatusUnauthorized)
	if resp.Detail() != "Not authenticated" {
		t.Fatalf("unexpected detail %v", resp.Detail())
	}
}
