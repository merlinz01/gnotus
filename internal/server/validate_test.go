package server

import (
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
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
		{"null", []byte("null"), "the request body must be a JSON object"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := c.post("/api/users/", tc.body, withHeader("Content-Type", "application/json")).
				expectStatus(http.StatusUnprocessableEntity)
			if resp.Detail() != tc.want {
				t.Fatalf("detail is %q, want %q", resp.Detail(), tc.want)
			}
		})
	}
}

// Test that JSON bodies must be sent with the JSON media type, so other
// sites' forms can't send them.
func TestJSONBodyNeedsContentType(t *testing.T) {
	env := newTestEnv(t)
	env.createUser("user", "password1", store.RoleUser)
	body := `{"username": "user", "password": "password1"}`
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		resp := env.client().post("/api/auth/login", body, withHeader("Content-Type", contentType)).
			expectStatus(http.StatusUnprocessableEntity)
		if want := "the request body must be JSON, sent with Content-Type: application/json"; resp.Detail() != want {
			t.Fatalf("%q: detail is %q", contentType, resp.Detail())
		}
	}
	for _, contentType := range []string{"application/json", "application/json; charset=utf-8", "Application/JSON"} {
		env.client().post("/api/auth/login", body, withHeader("Content-Type", contentType)).
			expectStatus(http.StatusOK)
	}
}

// Test that JSON bodies are limited to 64 KB, except those with a document's Markdown.
func TestJSONBodySizeLimit(t *testing.T) {
	env := newTestEnv(t)
	home := env.createHome()
	c := env.client().loginAs(env.admin())
	json := withHeader("Content-Type", "application/json")
	large := `{"query": "` + strings.Repeat("a", maxJSONBody) + `"}`
	resp := env.client().post("/api/docs/search", large, json).expectStatus(http.StatusUnprocessableEntity)
	if want := "the request body must be at most 64 KB"; resp.Detail() != want {
		t.Fatalf("detail is %q", resp.Detail())
	}
	markdown := strings.Repeat("a", 1<<20)
	c.post("/api/docs/preview", map[string]any{"markdown": markdown}).expectStatus(http.StatusOK)
	c.put("/api/docs/"+strconv.FormatInt(home.ID, 10), map[string]any{"markdown": markdown}).
		expectStatus(http.StatusOK)
}

// Test the length limits of usernames, titles and the site name.
func TestLengthLimits(t *testing.T) {
	env := newTestEnv(t)
	home := env.createHome()
	c := env.client().loginAs(env.admin())
	for _, tc := range []struct {
		method, path string
		body         map[string]any
		want         string
	}{
		{http.MethodPost, "/api/users/", map[string]any{"username": strings.Repeat("u", 51), "role": 1,
			"password": "password1"}, "username: must be at most 50 characters long"},
		{http.MethodPost, "/api/docs/", map[string]any{"parent_id": home.ID, "title": strings.Repeat("t", 256),
			"slug": "long"}, "title: must be at most 255 characters long"},
		{http.MethodPost, "/api/docs/", map[string]any{"parent_id": home.ID, "title": "", "slug": "empty"},
			"title: must be at least 1 character long"},
		{http.MethodPut, "/api/docs/" + strconv.FormatInt(home.ID, 10), map[string]any{"title": ""},
			"title: must be at least 1 character long"},
		{http.MethodPut, "/api/config", map[string]any{"site_name": strings.Repeat("s", 101)},
			"site_name: must be at most 100 characters long"},
	} {
		resp := c.do(tc.method, tc.path, tc.body).expectStatus(http.StatusUnprocessableEntity)
		if resp.Detail() != tc.want {
			t.Errorf("%s %s: detail is %q, want %q", tc.method, tc.path, resp.Detail(), tc.want)
		}
	}
	// Characters are counted, not bytes
	c.post("/api/users/", map[string]any{"username": strings.Repeat("é", 50), "role": 1, "password": "password1"}).
		expectStatus(http.StatusCreated)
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
