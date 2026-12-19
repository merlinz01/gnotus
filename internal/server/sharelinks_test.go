package server

import (
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/store"
)

func TestCreateShareLink(t *testing.T) {
	env := newTestEnv(t)
	home := env.createHome()
	doc := env.insertDoc(&store.Doc{Title: "Private", Slug: "private", ParentID: &home.ID})
	user := env.user()
	c := env.client().loginAs(user)

	// Expires in 7 days by default
	start := time.Now()
	data := c.post("/api/sharelinks/", map[string]any{"doc_id": doc.ID}).expectStatus(http.StatusCreated).Object()
	if data["doc_id"] != float64(doc.ID) || data["created_by_id"] != float64(user.ID) ||
		data["access_count"] != float64(0) || data["last_accessed_at"] != nil {
		t.Fatalf("link %v", data)
	}
	if token, _ := data["token"].(string); len(token) != 43 {
		t.Errorf("token %q", token)
	}
	expiresIn := func(data map[string]any) time.Duration {
		t.Helper()
		expiresAt, err := time.Parse(time.RFC3339Nano, data["expires_at"].(string))
		if err != nil {
			t.Fatal(err)
		}
		return expiresAt.Sub(start)
	}
	if d := expiresIn(data); d < 7*24*time.Hour-time.Minute || d > 7*24*time.Hour+time.Minute {
		t.Errorf("expires in %v", d)
	}
	// The link shows the private document to anyone
	env.client().get("/_share/" + data["token"].(string)).expectStatus(http.StatusOK)

	data = c.post("/api/sharelinks/", map[string]any{"doc_id": doc.ID, "expiration": "30days"}).
		expectStatus(http.StatusCreated).Object()
	if d := expiresIn(data); d < 30*24*time.Hour-time.Minute || d > 30*24*time.Hour+time.Minute {
		t.Errorf("expires in %v", d)
	}
	for _, expiration := range []any{"never", nil} {
		data = c.post("/api/sharelinks/", map[string]any{"doc_id": doc.ID, "expiration": expiration}).
			expectStatus(http.StatusCreated).Object()
		if data["expires_at"] != nil {
			t.Errorf("%v: expires at %v", expiration, data["expires_at"])
		}
	}
	// Every link has its own token
	links := c.get("/api/sharelinks/?doc_id=" + strconv.FormatInt(doc.ID, 10)).expectStatus(http.StatusOK).List()
	tokens := map[any]bool{}
	for _, l := range links {
		tokens[l.(map[string]any)["token"]] = true
	}
	if len(links) != 4 || len(tokens) != 4 {
		t.Errorf("%d links, %d tokens", len(links), len(tokens))
	}

	c.post("/api/sharelinks/", map[string]any{"doc_id": doc.ID, "expiration": "forever"}).
		expectStatus(http.StatusUnprocessableEntity)
	c.post("/api/sharelinks/", map[string]any{}).expectStatus(http.StatusUnprocessableEntity)
	c.post("/api/sharelinks/", map[string]any{"doc_id": 9999}).expectStatus(http.StatusNotFound)
	env.client().loginAs(env.viewer()).post("/api/sharelinks/", map[string]any{"doc_id": doc.ID}).
		expectStatus(http.StatusForbidden)
	env.client().post("/api/sharelinks/", map[string]any{"doc_id": doc.ID}).expectStatus(http.StatusUnauthorized)
}

func TestListShareLinks(t *testing.T) {
	env := newTestEnv(t)
	home := env.createHome()
	user, other, admin := env.user(), env.createUser("other", "", store.RoleUser), env.admin()
	for _, u := range []*store.User{user, other} {
		if err := env.db.CreateShareLink(t.Context(), &store.ShareLink{
			Token: u.Username + "-token", DocID: home.ID, CreatedByID: &u.ID,
		}); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/sharelinks/?doc_id=" + strconv.FormatInt(home.ID, 10)

	// Users see their own links, admins all of them
	links := env.client().loginAs(user).get(path).expectStatus(http.StatusOK).List()
	if len(links) != 1 || links[0].(map[string]any)["token"] != "user-token" {
		t.Errorf("user sees %v", links)
	}
	if links := env.client().loginAs(admin).get(path).expectStatus(http.StatusOK).List(); len(links) != 2 {
		t.Errorf("admin sees %d links", len(links))
	}
	env.client().loginAs(env.viewer()).get(path).expectStatus(http.StatusForbidden)
	env.client().loginAs(user).get("/api/sharelinks/?doc_id=9999").expectStatus(http.StatusNotFound)
}

func TestDeleteShareLink(t *testing.T) {
	env := newTestEnv(t)
	home := env.createHome()
	user, other := env.user(), env.createUser("other", "", store.RoleUser)
	link := func(token string, by *store.User) string {
		t.Helper()
		l := &store.ShareLink{Token: token, DocID: home.ID, CreatedByID: &by.ID}
		if err := env.db.CreateShareLink(t.Context(), l); err != nil {
			t.Fatal(err)
		}
		return "/api/sharelinks/" + strconv.FormatInt(l.ID, 10)
	}
	own, others := link("own", user), link("others", other)
	c := env.client().loginAs(user)

	// Users can only delete their own links, and others' look like they don't exist
	c.delete(others).expectStatus(http.StatusNotFound)
	env.client().loginAs(env.viewer()).delete(own).expectStatus(http.StatusForbidden)
	c.delete(own).expectStatus(http.StatusNoContent)
	env.client().get("/_share/own").expectStatus(http.StatusNotFound)
	c.delete(own).expectStatus(http.StatusNotFound)
	c.delete("/api/sharelinks/x").expectStatus(http.StatusUnprocessableEntity)

	// Admins can delete anyone's
	env.client().loginAs(env.admin()).delete(others).expectStatus(http.StatusNoContent)
	env.client().get("/_share/others").expectStatus(http.StatusNotFound)
}
