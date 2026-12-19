package server

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

// Test the validation errors, which give each problem as "name: message".
func TestValidationErrors(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	for _, tc := range []struct {
		name string
		body any
		want string
	}{
		{"missing fields", map[string]any{},
			"username: is required; role: is required; password: is required"},
		{"string as integer", map[string]any{"username": "bob", "role": "2", "password": "password1"},
			"role: must be an integer"},
		{"fraction as integer", map[string]any{"username": "bob", "role": 2.5, "password": "password1"},
			"role: must be an integer"},
		{"number as boolean", map[string]any{"username": "bob", "role": 2, "password": "password1",
			"is_active": 1}, "is_active: must be true or false"},
		{"string as boolean", map[string]any{"username": "bob", "role": 2, "password": "password1",
			"is_active": "yes"}, "is_active: must be true or false"},
		{"invalid role", map[string]any{"username": "bob", "role": 4, "password": "password1"},
			"role: must be 1, 2 or 3"},
		{"too short", map[string]any{"username": "bo", "role": 2, "password": "short"},
			"username: must be at least 3 characters long; password: must be at least 8 characters long"},
		{"number as string", map[string]any{"username": 5, "role": 2, "password": "password1"},
			"username: must be a string"},
		{"not an object", []any{1}, "the request body must be a JSON object"},
		{"null", nil, "the request body must be a JSON object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := c.post("/api/users/", tc.body).expectStatus(http.StatusUnprocessableEntity)
			if resp.Detail() != tc.want {
				t.Fatalf("detail is %q, want %q", resp.Detail(), tc.want)
			}
		})
	}
}

// Test that the errors don't repeat what was sent, like a password.
func TestValidationErrorsDontRepeatInput(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/users/", map[string]any{"password": "secret_password", "role": "x"}).
		expectStatus(http.StatusUnprocessableEntity)
	if strings.Contains(string(resp.Body), "secret_password") {
		t.Fatalf("the response repeats the password: %s", resp.Body)
	}
}

// Test that form and query values, which are strings, are parsed.
func TestValidationParsesQueryStrings(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.get("/api/sharelinks/?doc_id=x").expectStatus(http.StatusUnprocessableEntity)
	if resp.Detail() != "doc_id: must be an integer" {
		t.Fatalf("detail is %v", resp.Detail())
	}
	home := env.createHome()
	c.get("/api/sharelinks/?doc_id=" + strconv.FormatInt(home.ID, 10)).expectStatus(http.StatusOK)
}
