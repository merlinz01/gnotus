package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/search"
	"github.com/merlinz01/gnotus/internal/store"
)

// adminPagesDoc creates the home page and a private "Guide" document under it.
func adminPagesDoc(env *testEnv) *store.Doc {
	home := env.createHome()
	return env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Guide", Slug: "guide", Public: false})
}

func TestAdminPagesRequireLogin(t *testing.T) {
	for _, path := range []string{"/_admin", "/_users", "/_uploads", "/_settings", "/_search-index", "/_revisions/1"} {
		t.Run(path, func(t *testing.T) {
			env := newTestEnv(t)
			resp := env.client().get(path+"?_partial=1", noRedirect).expectStatus(http.StatusSeeOther)
			want := "/_login?next=" + strings.ReplaceAll(path, "/", "%2F")
			if got := resp.Header.Get("Location"); got != want {
				t.Fatalf("location %q, want %q", got, want)
			}
		})
	}
}

func TestAdminPagesForbidden(t *testing.T) {
	for _, tc := range []struct {
		path string
		role store.Role
	}{
		{"/_admin", store.RoleViewer},
		{"/_uploads", store.RoleViewer},
		{"/_revisions/1", store.RoleViewer},
		{"/_users", store.RoleUser},
		{"/_settings", store.RoleUser},
		{"/_search-index", store.RoleUser},
	} {
		t.Run(tc.path, func(t *testing.T) {
			env := newTestEnv(t)
			u := env.createUser("someone", "", tc.role)
			resp := env.client().loginAs(u).get(tc.path).expectStatus(http.StatusForbidden)
			assertContains(t, resp.Text(), "You do not have permission to view this page.")
		})
	}
}

func TestAdminIndex(t *testing.T) {
	env := newTestEnv(t)
	admin, user := env.admin(), env.user()
	c := env.client().loginAs(user)
	html := c.get("/_admin").expectStatus(http.StatusOK).Text()
	assertContains(t, html, `href="/_uploads"`)
	assertNotContains(t, html, `href="/_users"`)
	assertContains(t, html, `class="sidebar-action active"`)
	html = c.loginAs(admin).get("/_admin").Text()
	assertContains(t, html, `href="/_users"`)
	assertContains(t, html, `href="/_settings"`)
}

func TestUsersPage(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	for i := range 12 {
		u := &store.User{Username: fmt.Sprintf("user%02d", i), PasswordHash: "x", Role: store.RoleUser, IsActive: i != 3}
		if err := env.db.CreateUser(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	c := env.client().loginAs(admin)
	html := c.get("/_users").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "Page 1 of 2 (13 items)")
	if n := strings.Count(html, `data-action="edit-user"`); n != 10 {
		t.Fatalf("%d users shown, want 10", n)
	}
	assertContains(t, html, `data-username="admin"`)
	assertContains(t, html, `data-username="user03"`)
	assertContains(t, html, `class="user-inactive"`)
	assertContains(t, html, `<a href="?page=2&amp;size=10" class="btn btn-sm">Next</a>`)

	html = c.get("/_users?page=2&size=10").Text()
	assertContains(t, html, "Page 2 of 2 (13 items)")
	if n := strings.Count(html, `data-action="edit-user"`); n != 3 {
		t.Fatalf("%d users shown, want 3", n)
	}
	html = c.get("/_users?size=-1").Text()
	assertContains(t, html, "Page 1 of 1 (13 items)")
	if n := strings.Count(html, `data-action="edit-user"`); n != 13 {
		t.Fatalf("%d users shown, want 13", n)
	}
	// Invalid parameters fall back to the defaults
	assertContains(t, c.get("/_users?size=7&page=abc").Text(), "Page 1 of 2 (13 items)")
}

func TestUploadsPage(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	doc := adminPagesDoc(env)
	for _, u := range []*store.Upload{
		{Filename: "a <b>.png", ContentType: "image/png", Size: 2048, StoragePath: "a.png", DocID: &doc.ID},
		{Filename: "b.pdf", ContentType: "application/pdf", Size: 10, Public: true, StoragePath: "b.pdf"},
	} {
		if err := env.db.CreateUpload(t.Context(), u); err != nil {
			t.Fatal(err)
		}
	}
	html := env.client().loginAs(user).get("/_uploads").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "a &lt;b&gt;.png")
	assertContains(t, html, "/download/a%20%3Cb%3E.png")
	assertContains(t, html, "2.00 KB")
	assertContains(t, html, "10 B")
	assertContains(t, html, fmt.Sprintf(`href="/_edit/%d"`, doc.ID))
	assertContains(t, html, fmt.Sprintf(`<option value="%d" data-public="false">Guide</option>`, doc.ID))
}

func TestUploadsPageEmpty(t *testing.T) {
	env := newTestEnv(t)
	html := env.client().loginAs(env.user()).get("/_uploads").Text()
	assertContains(t, html, "No uploads found.")
	assertContains(t, html, "Page 1 of 0 (0 items)")
}

func TestSettingsPage(t *testing.T) {
	env := newTestEnv(t)
	ctx := t.Context()
	if err := env.db.SetSetting(ctx, "site_name", "My Docs"); err != nil {
		t.Fatal(err)
	}
	if err := env.db.SetSetting(ctx, "primary_color", "#112233"); err != nil {
		t.Fatal(err)
	}
	env.srv.InvalidateCaches()
	c := env.client().loginAs(env.admin())
	html := c.get("/_settings").expectStatus(http.StatusOK).Text()
	assertContains(t, html, `name="site_name" class="input" value="My Docs"`)
	assertContains(t, html, `value="#112233"`)
	// Only the text field may use the field name as its id, since the script
	// reads the values with form.elements[name]
	assertContains(t, html, `id="primary_color-picker"`)
	if n := strings.Count(html, `id="primary_color"`); n != 1 {
		t.Fatalf(`id="primary_color" appears %d times`, n)
	}
	// There's no custom icon to revert
	assertContains(t, html, `data-action="revert-icon" hidden`)
	if err := env.db.SetSetting(ctx, "site_icon_upload_id", 5); err != nil {
		t.Fatal(err)
	}
	env.srv.InvalidateCaches()
	assertNotContains(t, c.get("/_settings").Text(), `data-action="revert-icon" hidden`)
}

func TestSearchIndexPageDisabled(t *testing.T) {
	env := newTestEnv(t)
	adminPagesDoc(env)
	c := env.client().loginAs(env.admin())
	assertContains(t, c.get("/_admin").Text(), `href="/_search-index"`)
	html := c.get("/_search-index").expectStatus(http.StatusOK).Text()
	// Search is disabled in the tests
	assertContains(t, html, "Search is disabled")
	if !regexp.MustCompile(`type="submit" class="btn btn-primary"\s+disabled`).MatchString(html) {
		t.Fatalf("the submit button isn't disabled:\n%s", html)
	}
	assertNotContains(t, html, "search-index-stats")
}

// adminPagesFakeMeilisearch serves the index status from a fake Meilisearch,
// in place of the Python test's patched get_index_status.
func adminPagesFakeMeilisearch(t *testing.T, status search.IndexStatus) string {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case status.Error != "":
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprintf(w, `{"message": %q, "code": "internal"}`, status.Error)
		case !status.Exists:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"message": "Index not found", "code": "index_not_found"}`)
		case strings.HasSuffix(r.URL.Path, "/stats"):
			fmt.Fprintf(w, `{"numberOfDocuments": %d, "isIndexing": %t}`, status.DocumentCount, status.IsIndexing)
		case strings.HasSuffix(r.URL.Path, "/settings/filterable-attributes"):
			if status.Configured {
				fmt.Fprint(w, `["public"]`)
			} else {
				fmt.Fprint(w, `[]`)
			}
		default:
			if status.UpdatedAt != nil {
				fmt.Fprintf(w, `{"updatedAt": %q}`, status.UpdatedAt.Format(time.RFC3339Nano))
			} else {
				fmt.Fprint(w, `{"updatedAt": null}`)
			}
		}
	}))
	t.Cleanup(ts.Close)
	return ts.URL
}

func TestSearchIndexPageStatus(t *testing.T) {
	updated := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	for _, tc := range []struct {
		status      search.IndexStatus
		label, hint string
	}{
		{search.IndexStatus{Error: "Connection refused"}, "Unavailable", "Connection refused"},
		{search.IndexStatus{}, "Not created", "been created yet"},
		{search.IndexStatus{Exists: true, DocumentCount: 2}, "Not set up", "missing settings"},
		{search.IndexStatus{Exists: true, Configured: true, IsIndexing: true}, "Indexing", "processing changes"},
		{search.IndexStatus{Exists: true, Configured: true, DocumentCount: 1}, "Out of date", "number of indexed documents"},
		{search.IndexStatus{Exists: true, Configured: true, DocumentCount: 2, UpdatedAt: &updated}, "Up to date", ""},
	} {
		t.Run(tc.label, func(t *testing.T) {
			meiliURL := adminPagesFakeMeilisearch(t, tc.status)
			env := newTestEnv(t, func(s *config.Settings) {
				s.DisableSearch = false
				s.MeilisearchURL = meiliURL
			})
			adminPagesDoc(env)
			resp := env.client().loginAs(env.admin()).get("/_search-index").expectStatus(http.StatusOK)
			html := resp.Text()
			assertNotContains(t, html, "Search is disabled")
			if !regexp.MustCompile(`type="submit" class="btn btn-primary"\s*>`).MatchString(html) {
				t.Fatalf("the submit button is disabled:\n%s", html)
			}
			assertContains(t, html, ">"+tc.label+"</span>")
			if !regexp.MustCompile(`<dt>Documents</dt>\s*<dd>2</dd>`).MatchString(html) {
				t.Fatalf("the document count isn't 2:\n%s", html)
			}
			if strings.Contains(html, "<dt>Indexed documents</dt>") != tc.status.Exists {
				t.Fatalf("indexed documents shown: %t, want %t", !tc.status.Exists, tc.status.Exists)
			}
			if tc.hint != "" {
				assertContains(t, html, tc.hint)
			} else {
				assertNotContains(t, html, "settings-hint")
			}
			if tc.status.UpdatedAt != nil {
				// html/template escapes the "+" in attributes, which is equivalent in HTML
				assertContains(t, html, `datetime="2026-01-02T03:04:00&#43;00:00"`)
			}
		})
	}
}

func TestRevisionsPage(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	doc := adminPagesDoc(env)
	ctx := context.Background()
	first := &store.Revision{DocID: doc.ID, Markdown: "Hello world", HTML: "<p>Hello world</p>", CreatedByID: &user.ID}
	if err := env.db.CreateRevision(ctx, first); err != nil {
		t.Fatal(err)
	}
	second := &store.Revision{DocID: doc.ID, Markdown: "Hello there world", HTML: "<p>Hello there world</p>"}
	if err := env.db.CreateRevision(ctx, second); err != nil {
		t.Fatal(err)
	}
	c := env.client().loginAs(user)
	html := c.get(fmt.Sprintf("/_revisions/%d", doc.ID)).expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<title>Revisions - Guide - Gnotus</title>")
	i2 := strings.Index(html, fmt.Sprintf(`data-revision-id="%d"`, second.ID))
	i1 := strings.Index(html, fmt.Sprintf(`data-revision-id="%d"`, first.ID))
	if i1 < 0 || i2 < 0 || i2 > i1 {
		t.Fatalf("revisions not listed newest first (second at %d, first at %d):\n%s", i2, i1, html)
	}
	assertContains(t, html, "<td>user</td>")
	assertContains(t, html, "<td>Unknown User</td>")

	html = c.get(fmt.Sprintf("/_partial/revision/%d", second.ID)).expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<p>Hello there world</p>")
	if !strings.Contains(html, `Hello <span class="diff-added">there </span>world`) {
		t.Fatalf("diff not shown:\n%s", html)
	}

	html = c.get(fmt.Sprintf("/_partial/revision/%d", first.ID)).Text()
	assertContains(t, html, "This is the first revision.")
	assertContains(t, html, "by <strong>user</strong>")
}

func TestRevisionsPageNotFound(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.user())
	c.get("/_revisions/999").expectStatus(http.StatusNotFound)
	resp := c.get("/_revisions/abc").expectStatus(http.StatusNotFound)
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("content type %q", ct)
	}
	c.get("/_partial/revision/999").expectStatus(http.StatusNotFound)
}

func TestRevisionPartialForbidden(t *testing.T) {
	env := newTestEnv(t)
	viewer := env.viewer()
	doc := adminPagesDoc(env)
	revision := &store.Revision{DocID: doc.ID, Markdown: "Secret", HTML: "<p>Secret</p>"}
	if err := env.db.CreateRevision(t.Context(), revision); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/_partial/revision/%d", revision.ID)
	c := env.client()
	c.get(path).expectStatus(http.StatusForbidden)
	c.loginAs(viewer).get(path).expectStatus(http.StatusForbidden)
}

func TestWordDiff(t *testing.T) {
	got := wordDiff("one two three", "one 2 three four")
	want := []diffPart{
		{"", "one "},
		{"removed", "two"},
		{"added", "2"},
		{"", " three"},
		{"added", " four"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wordDiff = %v, want %v", got, want)
	}
	if got := wordDiff("same", "same"); !reflect.DeepEqual(got, []diffPart{{"", "same"}}) {
		t.Fatalf("wordDiff = %v", got)
	}
}

func TestFormatSize(t *testing.T) {
	for _, tc := range []struct {
		size int64
		want string
	}{
		{0, "0 B"},
		{1023, "1023 B"},
		{1536, "1.50 KB"},
		{5 * 1024 * 1024, "5.00 MB"},
		{3 * 1024 * 1024 * 1024 * 1024, "3072.00 GB"},
	} {
		if got := formatSize(tc.size); got != tc.want {
			t.Errorf("formatSize(%d) = %q, want %q", tc.size, got, tc.want)
		}
	}
}
