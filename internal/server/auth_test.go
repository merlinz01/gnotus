package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/password"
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

// Test that deactivating or deleting a user ends their sessions.
func TestSessionEndsWhenUserDeactivatedOrDeleted(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	deactivated := env.createUser("deactivated", "", store.RoleAdmin)
	deleted := env.createUser("deleted", "", store.RoleAdmin)
	c1 := env.client().loginAs(deactivated)
	c2 := env.client().loginAs(deleted)
	c1.get("/_admin").expectStatus(http.StatusOK)
	c2.get("/_admin").expectStatus(http.StatusOK)

	a := env.client().loginAs(admin)
	a.put("/api/users/"+strconv.FormatInt(deactivated.ID, 10),
		map[string]any{"is_active": false}).expectStatus(http.StatusOK)
	a.delete("/api/users/" + strconv.FormatInt(deleted.ID, 10)).expectStatus(http.StatusNoContent)

	for _, c := range []*testClient{c1, c2} {
		resp := c.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
		if !slices.ContainsFunc(resp.Header.Values("Set-Cookie"), func(v string) bool {
			return strings.HasPrefix(v, testSessionCookie+"=null;")
		}) {
			t.Fatalf("session cookie not removed: %q", resp.Header.Values("Set-Cookie"))
		}
		if resp := c.get("/_admin"); resp.Request.URL.Path != "/_login" {
			t.Fatalf("/_admin ended at %s", resp.Request.URL)
		}
	}
}

// Test that changing a password ends the user's other sessions,
// but not the one that changed it.
func TestChangingPasswordEndsOtherSessions(t *testing.T) {
	env := newTestEnv(t)
	user := env.createUser("user", "old_password", store.RoleUser)
	this := env.client().loginAs(user)
	other := env.client().loginAs(user)
	this.post("/api/users/"+strconv.FormatInt(user.ID, 10)+"/change-password", map[string]any{
		"old_password": "old_password", "new_password": "new_password",
	}).expectStatus(http.StatusNoContent)
	this.get("/api/auth/user").expectStatus(http.StatusOK)
	other.get("/api/auth/user").expectStatus(http.StatusUnauthorized)

	// Logging in again works
	other.post("/api/auth/login", map[string]any{"username": "user", "password": "new_password"}).
		expectStatus(http.StatusOK)
	other.get("/api/auth/user").expectStatus(http.StatusOK)
}

// Test that an admin resetting a user's password ends the user's sessions,
// but not the admin's.
func TestPasswordResetEndsSessions(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	user := env.user()
	a := env.client().loginAs(admin)
	u := env.client().loginAs(user)
	a.post("/api/users/"+strconv.FormatInt(user.ID, 10)+"/change-password", map[string]any{
		"old_password": "", "new_password": "new_password",
	}).expectStatus(http.StatusNoContent)
	u.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
	a.get("/api/auth/user").expectStatus(http.StatusOK)
}

// Test that reactivating a user doesn't bring back the sessions they had.
func TestReactivatingDoesNotRestoreSessions(t *testing.T) {
	env := newTestEnv(t)
	a := env.client().loginAs(env.admin())
	user := env.user()
	u := env.client().loginAs(user)
	path := "/api/users/" + strconv.FormatInt(user.ID, 10)
	a.put(path, map[string]any{"is_active": false}).expectStatus(http.StatusOK)
	a.put(path, map[string]any{"is_active": true}).expectStatus(http.StatusOK)
	u.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
}

// Test that sessions from before session versions, without one, keep working
// until the user's sessions are ended.
func TestSessionWithoutVersion(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	c := env.client()
	data := base64.StdEncoding.EncodeToString(fmt.Appendf(nil, `{"user_id": %d}`, user.ID))
	c.setCookie(testSessionCookie, env.srv.sessionSigner.SignTimestamped(data, time.Now()))
	c.get("/api/auth/user").expectStatus(http.StatusOK)
	if err := env.db.EndSessions(t.Context(), user); err != nil {
		t.Fatal(err)
	}
	c.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
}

// Test that logging in replaces a hash made with other parameters, like
// those of older versions, with one made with the current ones.
func TestLoginUpgradesPasswordHash(t *testing.T) {
	env := newTestEnv(t)
	// Made with argon2-cffi with t=2
	const oldHash = "$argon2id$v=19$m=65536,t=2,p=4$vCU6JQDQsv0N0kq57ZGLuQ$TlYBRJ5Bvbj4PpRh8QWjl/IXHDA13P2wRULnw+iqKvA"
	user := &store.User{Username: "user", PasswordHash: oldHash, Role: store.RoleUser, IsActive: true}
	if err := env.db.CreateUser(t.Context(), user); err != nil {
		t.Fatal(err)
	}

	// Not with the wrong password
	env.client().post("/api/auth/login", map[string]any{"username": "user", "password": "wrong"}).
		expectStatus(http.StatusUnauthorized)
	if hash := env.reloadUser(user.ID).PasswordHash; hash != oldHash {
		t.Fatalf("hash changed to %q after a failed login", hash)
	}

	env.client().post("/api/auth/login", map[string]any{"username": "user", "password": "s3cret pw"}).
		expectStatus(http.StatusOK)
	hash := env.reloadUser(user.ID).PasswordHash
	if ok, rehash := password.Check(hash, "s3cret pw"); hash == oldHash || !ok || rehash {
		t.Fatalf("hash %q after logging in", hash)
	}
	// And the new hash works
	env.client().post("/api/auth/login", map[string]any{"username": "user", "password": "s3cret pw"}).
		expectStatus(http.StatusOK)
}
