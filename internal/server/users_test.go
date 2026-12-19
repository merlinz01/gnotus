package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/password"
	"github.com/merlinz01/gnotus/internal/store"
)

// usersExpectDetail fails the test unless the response's body is exactly {"detail": detail}.
func usersExpectDetail(t *testing.T, resp *testResponse, detail string) {
	t.Helper()
	data := resp.Object()
	if len(data) != 1 || data["detail"] != detail {
		t.Fatalf("got %s, want detail %q", resp.Body, detail)
	}
}

// usersExpectUser fails the test unless the response is the user's data.
func usersExpectUser(t *testing.T, data map[string]any, id any, username string, role store.Role, isActive bool) {
	t.Helper()
	want := map[string]any{
		"id":         id,
		"username":   username,
		"role":       float64(role),
		"created_at": data["created_at"],
		"updated_at": data["updated_at"],
		"is_active":  isActive,
	}
	if len(data) != len(want) {
		t.Fatalf("got %v, want %v", data, want)
	}
	for k, v := range want {
		if data[k] != v {
			t.Fatalf("got %v, want %v", data, want)
		}
	}
	for _, k := range []string{"created_at", "updated_at"} {
		if _, ok := data[k].(string); !ok {
			t.Fatalf("%s isn't a string: %v", k, data[k])
		}
	}
}

func TestCreateUser(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/users/", map[string]any{
		"username": "newuser",
		"password": "newpassword",
		"role":     store.RoleUser,
	}).expectStatus(http.StatusCreated)
	data := resp.Object()
	usersExpectUser(t, data, data["id"], "newuser", store.RoleUser, true)
	id, _ := data["id"].(float64)
	if _, err := env.db.UserByID(t.Context(), int64(id)); err != nil {
		t.Fatal(err)
	}
}

func TestCreateUserUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.user())
	resp := c.post("/api/users/", map[string]any{
		"username": "newuser",
		"password": "newpassword",
		"role":     store.RoleUser,
	}).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can create new users")
}

func TestCreateUserUsernameExists(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	resp := c.post("/api/users/", map[string]any{
		"username": admin.Username,
		"password": "newpassword",
		"role":     store.RoleUser,
	}).expectStatus(http.StatusBadRequest)
	usersExpectDetail(t, resp, "Username already exists")
}

func TestCreateUserWithInactive(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/users/", map[string]any{
		"username":  "inactiveuser",
		"password":  "newpassword",
		"role":      store.RoleUser,
		"is_active": false,
	}).expectStatus(http.StatusCreated)
	data := resp.Object()
	if data["is_active"] != false {
		t.Fatalf("is_active is %v", data["is_active"])
	}
	id, _ := data["id"].(float64)
	user, err := env.db.UserByID(t.Context(), int64(id))
	if err != nil {
		t.Fatal(err)
	}
	if user.IsActive {
		t.Fatal("user is active")
	}
}

func TestUpdateUser(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	user := env.user()
	c := env.client().loginAs(admin)
	resp := c.put(fmt.Sprintf("/api/users/%d", user.ID), map[string]any{
		"username":  "updateduser",
		"role":      store.RoleAdmin,
		"is_active": false,
	}).expectStatus(http.StatusOK)
	usersExpectUser(t, resp.Object(), float64(user.ID), "updateduser", store.RoleAdmin, false)
	updated, err := env.db.UserByID(t.Context(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Username != "updateduser" || updated.Role != store.RoleAdmin {
		t.Fatalf("user not updated: %+v", updated)
	}
}

// Test that the only active admin can't be demoted, deactivated or deleted,
// which would leave no one able to manage the users.
func TestKeepAnActiveAdmin(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	path := fmt.Sprintf("/api/users/%d", admin.ID)
	for body, detail := range map[string]string{
		`{"role": 1}`:          "Cannot change the role of the only active admin",
		`{"is_active": false}`: "Cannot deactivate the only active admin",
	} {
		resp := c.put(path, body, withHeader("Content-Type", "application/json")).
			expectStatus(http.StatusBadRequest)
		usersExpectDetail(t, resp, detail)
	}
	usersExpectDetail(t, c.delete(path).expectStatus(http.StatusBadRequest),
		"Cannot delete the only active admin")
	// Other changes to the admin are allowed
	c.put(path, map[string]any{"username": "boss", "role": store.RoleAdmin, "is_active": true}).
		expectStatus(http.StatusOK)

	// An inactive admin doesn't count
	other := env.createUser("other", "", store.RoleAdmin)
	c.put(fmt.Sprintf("/api/users/%d", other.ID), map[string]any{"is_active": false}).
		expectStatus(http.StatusOK)
	c.delete(path).expectStatus(http.StatusBadRequest)

	// With another active admin, the admin can demote themselves
	c.put(fmt.Sprintf("/api/users/%d", other.ID), map[string]any{"is_active": true}).
		expectStatus(http.StatusOK)
	c.put(path, map[string]any{"role": store.RoleUser}).expectStatus(http.StatusOK)
	if u := env.reloadUser(admin.ID); u.Role != store.RoleUser || u.Username != "boss" {
		t.Fatalf("user %+v", u)
	}
}

func TestUpdateUserUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	admin := env.admin()
	c := env.client().loginAs(user)
	resp := c.put(fmt.Sprintf("/api/users/%d", admin.ID), map[string]any{
		"username": "updateduser",
		"role":     store.RoleAdmin,
	}).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can update other users")
}

func TestUpdateUserNotFound(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.put("/api/users/9999", map[string]any{
		"username": "updateduser",
		"role":     store.RoleAdmin,
	}).expectStatus(http.StatusNotFound)
	usersExpectDetail(t, resp, "User not found")
}

func TestUpdateOwnRoleUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	c := env.client().loginAs(user)
	resp := c.put(fmt.Sprintf("/api/users/%d", user.ID), map[string]any{
		"username": user.Username,
		"role":     store.RoleAdmin,
	}).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can change user roles")
}

func TestUpdateUsernameExists(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	user := env.user()
	c := env.client().loginAs(admin)
	resp := c.put(fmt.Sprintf("/api/users/%d", user.ID), map[string]any{
		"username": admin.Username,
		"role":     user.Role,
	}).expectStatus(http.StatusBadRequest)
	usersExpectDetail(t, resp, "Username already exists")
}

func TestUpdateUsernameUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	admin := env.admin()
	c := env.client().loginAs(user)
	resp := c.put(fmt.Sprintf("/api/users/%d", admin.ID), map[string]any{
		"username": "updateduser",
	}).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can update other users")
}

func TestUpdateUserIsActiveUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	c := env.client().loginAs(user)
	resp := c.put(fmt.Sprintf("/api/users/%d", user.ID), map[string]any{
		"is_active": false,
	}).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can change user active status")
}

func TestDeleteUser(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	user := env.user()
	c := env.client().loginAs(admin)
	c.delete(fmt.Sprintf("/api/users/%d", user.ID)).expectStatus(http.StatusNoContent)
	if _, err := env.db.UserByID(t.Context(), user.ID); err != store.ErrNotFound {
		t.Fatalf("user not deleted: %v", err)
	}
}

func TestDeleteUserUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	admin := env.admin()
	c := env.client().loginAs(user)
	resp := c.delete(fmt.Sprintf("/api/users/%d", admin.ID)).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can delete users")
}

func TestEndSessions(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	user := env.user()
	session := env.client().loginAs(user)
	c := env.client().loginAs(admin)
	c.post(fmt.Sprintf("/api/users/%d/end-sessions", user.ID), nil).expectStatus(http.StatusNoContent)
	session.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
	env.client().loginAs(env.reloadUser(user.ID)).get("/api/auth/user").expectStatus(http.StatusOK)
}

// Test that an admin ending their own sessions stays logged in where they did it.
func TestEndOwnSessions(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	elsewhere := env.client().loginAs(admin)
	c := env.client().loginAs(admin)
	c.post(fmt.Sprintf("/api/users/%d/end-sessions", admin.ID), nil).expectStatus(http.StatusNoContent)
	c.get("/api/auth/user").expectStatus(http.StatusOK)
	elsewhere.get("/api/auth/user").expectStatus(http.StatusUnauthorized)
}

func TestEndSessionsUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	admin := env.admin()
	adminSession := env.client().loginAs(admin)
	c := env.client().loginAs(user)
	resp := c.post(fmt.Sprintf("/api/users/%d/end-sessions", admin.ID), nil).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can end users' sessions")
	adminSession.get("/api/auth/user").expectStatus(http.StatusOK)
}

func TestEndSessionsNotFound(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	c.post("/api/users/999/end-sessions", nil).expectStatus(http.StatusNotFound)
}

func TestDeleteUserNotFound(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.delete("/api/users/9999").expectStatus(http.StatusNotFound)
	usersExpectDetail(t, resp, "User not found")
}

// usersCheckPassword fails the test unless the user's password in the database is pw.
func usersCheckPassword(t *testing.T, env *testEnv, id int64, pw string) {
	t.Helper()
	user, err := env.db.UserByID(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := password.Check(user.PasswordHash, pw); !ok {
		t.Fatalf("password of user %d isn't %q", id, pw)
	}
}

func TestChangeUserPasswordAdmin(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	user := env.createUser("user", "user_password", store.RoleUser)
	c := env.client().loginAs(admin)
	c.post(fmt.Sprintf("/api/users/%d/change-password", user.ID), map[string]any{
		"old_password": "",
		"new_password": "newpassword123",
	}).expectStatus(http.StatusNoContent)
	usersCheckPassword(t, env, user.ID, "newpassword123")
}

func TestChangeUserPasswordSelf(t *testing.T) {
	env := newTestEnv(t)
	user := env.createUser("user", "user_password", store.RoleUser)
	c := env.client().loginAs(user)
	c.post(fmt.Sprintf("/api/users/%d/change-password", user.ID), map[string]any{
		"old_password": "user_password",
		"new_password": "newpassword123",
	}).expectStatus(http.StatusNoContent)
	usersCheckPassword(t, env, user.ID, "newpassword123")
}

func TestChangeUserPasswordUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	admin := env.createUser("admin", "admin_password", store.RoleAdmin)
	c := env.client().loginAs(user)
	resp := c.post(fmt.Sprintf("/api/users/%d/change-password", admin.ID), map[string]any{
		"old_password": "",
		"new_password": "newpassword123",
	}).expectStatus(http.StatusForbidden)
	usersExpectDetail(t, resp, "Only admins can change other users' passwords")
}

func TestChangeUserPasswordNotFound(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/users/9999/change-password", map[string]any{
		"old_password": "",
		"new_password": "newpassword123",
	}).expectStatus(http.StatusNotFound)
	usersExpectDetail(t, resp, "User not found")
}

func TestChangeUserPasswordInvalidOldPassword(t *testing.T) {
	env := newTestEnv(t)
	user := env.createUser("user", "user_password", store.RoleUser)
	c := env.client().loginAs(user)
	resp := c.post(fmt.Sprintf("/api/users/%d/change-password", user.ID), map[string]any{
		"old_password": "wrongpassword",
		"new_password": "newpassword123",
	}).expectStatus(http.StatusBadRequest)
	usersExpectDetail(t, resp, "Old password is incorrect")
}

func TestCheckNewUser(t *testing.T) {
	for _, tc := range []struct{ username, password, want string }{
		{"alice", "password1", ""},
		{"al", "password1", "username: must be at least 3 characters long"},
		{strings.Repeat("a", 51), "password1", "username: must be at most 50 characters long"},
		{"alice", "short", "password: must be at least 8 characters long"},
	} {
		err := CheckNewUser(tc.username, tc.password)
		if got := fmt.Sprint(err); (err == nil) != (tc.want == "") || (err != nil && got != tc.want) {
			t.Errorf("CheckNewUser(%q, %q) = %v, want %q", tc.username, tc.password, err, tc.want)
		}
	}
}
