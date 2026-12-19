package server

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/store"
)

// docsEmpty inserts a document with empty content under the parent, which
// may be nil for a document without a parent.
func docsEmpty(env *testEnv, parent *store.Doc, title, slug, urlpath string, public bool) *store.Doc {
	d := &store.Doc{Title: title, Slug: slug, URLPath: urlpath, Public: public}
	if parent != nil {
		d.ParentID = &parent.ID
	}
	return env.insertDoc(d)
}

// docsExpectDetail fails the test unless the response's detail is the message.
func docsExpectDetail(t *testing.T, resp *testResponse, detail string) {
	t.Helper()
	if got := resp.Detail(); got != detail {
		t.Fatalf("detail %v, want %q", got, detail)
	}
}

// docsExpectDetailContains fails the test unless the response's detail contains the text.
func docsExpectDetailContains(t *testing.T, resp *testResponse, text string) {
	t.Helper()
	got, _ := resp.Detail().(string)
	if !strings.Contains(got, text) {
		t.Fatalf("detail %v doesn't contain %q", resp.Detail(), text)
	}
}

// docsExpectJSON compares a decoded JSON object with the expected values.
func docsExpectJSON(t *testing.T, got, want map[string]any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v\nwant %#v", got, want)
	}
}

func docsRevisionCount(t *testing.T, env *testEnv, docID int64) int {
	t.Helper()
	n, err := env.db.CountRevisions(t.Context(), docID)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreateDocRequiresParent(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/docs/", map[string]any{"title": "Test Document", "slug": "test-document"})
	resp.expectStatus(http.StatusUnprocessableEntity)
	detail := resp.Detail().([]any)[0].(map[string]any)
	if !reflect.DeepEqual(detail["loc"], []any{"body", "parent_id"}) {
		t.Fatalf("loc %v", detail["loc"])
	}
	if detail["msg"] != "Field required" {
		t.Fatalf("msg %v", detail["msg"])
	}
}

func TestCreateDocUnderHome(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	resp := c.post("/api/docs/", map[string]any{
		"title": "Test Document", "slug": "test-document", "parent_id": home.ID,
	}).expectStatus(http.StatusCreated)
	data := resp.Object()
	docsExpectJSON(t, data, map[string]any{
		"id":            data["id"],
		"title":         "Test Document",
		"slug":          "test-document",
		"urlpath":       "/test-document",
		"parent_id":     float64(home.ID),
		"public":        false,
		"created_at":    data["created_at"],
		"updated_at":    data["updated_at"],
		"updated_by_id": float64(admin.ID),
		"markdown":      "",
		"html":          "",
		"subtitles":     []any{},
	})
	env.reloadDoc(int64(data["id"].(float64)))
}

func TestCreateChildDoc(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	parent := docsEmpty(env, home, "Parent Document", "parent", "/parent", false)
	resp := c.post("/api/docs/", map[string]any{
		"title": "Child Document", "slug": "child", "parent_id": parent.ID,
	}).expectStatus(http.StatusCreated)
	data := resp.Object()
	docsExpectJSON(t, data, map[string]any{
		"id":            data["id"],
		"title":         "Child Document",
		"slug":          "child",
		"urlpath":       "/parent/child",
		"parent_id":     float64(parent.ID),
		"public":        false,
		"created_at":    data["created_at"],
		"updated_at":    data["updated_at"],
		"updated_by_id": float64(admin.ID),
		"markdown":      "",
		"html":          "",
		"subtitles":     []any{},
	})
	env.reloadDoc(int64(data["id"].(float64)))
}

func TestCreateDocWithInvalidParent(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/docs/", map[string]any{
		"title": "Invalid Parent Document", "slug": "invalid-parent-document", "parent_id": 9999,
	}).expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "Parent document not found")
}

func TestCreateDocWithExistingSlug(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	docsEmpty(env, home, "Existing Document", "existing", "/existing", false)
	resp := c.post("/api/docs/", map[string]any{
		"title": "Duplicate Slug Document", "slug": "existing", "parent_id": home.ID,
	}).expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "A sibling document with slug 'existing' already exists")
}

func TestCreateDocWithInvalidSlug(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	resp := c.post("/api/docs/", map[string]any{
		"title": "Invalid Slug Document", "slug": `invalid\slug`, "parent_id": home.ID,
	}).expectStatus(http.StatusBadRequest)
	docsExpectDetailContains(t, resp, "Invalid URL slug")
}

func TestCreateDocUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.viewer())
	home := env.createHome()
	resp := c.post("/api/docs/", map[string]any{
		"title": "Unauthorized Document", "slug": "unauthorized-document", "parent_id": home.ID,
	}).expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "You do not have permission to create documents")
}

func TestUpdateDoc(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	doc := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Document to Update", Slug: "doc-to-update",
		URLPath: "/doc-to-update", UpdatedByID: &admin.ID})
	doc2 := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Another Document", Slug: "another-doc",
		URLPath: "/another-doc", UpdatedByID: &admin.ID})
	resp := c.put(fmt.Sprintf("/api/docs/%d", doc.ID), map[string]any{
		"parent_id": doc2.ID,
		"title":     "Updated Document Title",
		"slug":      "updated-doc",
		"public":    true,
		"markdown":  "# Updated Markdown Content",
	}).expectStatus(http.StatusOK)
	data := resp.Object()
	docsExpectJSON(t, data, map[string]any{
		"id":            float64(doc.ID),
		"title":         "Updated Document Title",
		"slug":          "updated-doc",
		"urlpath":       "/another-doc/updated-doc",
		"parent_id":     float64(doc2.ID),
		"public":        true,
		"created_at":    data["created_at"],
		"updated_at":    data["updated_at"],
		"updated_by_id": float64(admin.ID),
		"markdown":      "# Updated Markdown Content",
		"html":          `<h1 id="section-updated-markdown-content">Updated Markdown Content<a class="heading-anchor" href="#section-updated-markdown-content">#</a></h1>` + "\n",
		"subtitles": []any{map[string]any{
			"hash":  "section-updated-markdown-content",
			"title": "Updated Markdown Content",
		}},
	})
	if n := docsRevisionCount(t, env, doc.ID); n != 1 {
		t.Fatalf("%d revisions, want 1", n)
	}
}

func TestUpdateDocWithInvalidID(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.put("/api/docs/9999", map[string]any{
		"title": "Invalid Update Document", "slug": "invalid-update",
	}).expectStatus(http.StatusNotFound)
	docsExpectDetail(t, resp, "Document not found")
}

func TestUpdateDocUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.viewer())
	doc := docsEmpty(env, nil, "Unauthorized Update Document", "unauthorized-update", "/unauthorized-update", false)
	resp := c.put(fmt.Sprintf("/api/docs/%d", doc.ID), map[string]any{
		"title": "Unauthorized Update Attempt", "slug": "unauthorized-update-attempt",
	}).expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "You do not have permission to update this document")
}

func TestUpdateDocParentZeroRejected(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	parent := docsEmpty(env, home, "Parent Document", "parent-doc", "/parent-doc", false)
	doc := env.insertDoc(&store.Doc{ParentID: &parent.ID, Title: "Document with Parent", Slug: "doc-with-parent",
		URLPath: "/parent-doc/doc-with-parent", UpdatedByID: &admin.ID})
	resp := c.put(fmt.Sprintf("/api/docs/%d", doc.ID), map[string]any{"parent_id": 0}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "Parent document not found")
}

func TestUpdateDocWithInvalidParent(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	doc := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Document with Invalid Parent",
		Slug: "doc-invalid-parent", URLPath: "/doc-invalid-parent", UpdatedByID: &admin.ID})
	resp := c.put(fmt.Sprintf("/api/docs/%d", doc.ID), map[string]any{"parent_id": 9999}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "Parent document not found")
}

func TestUpdateDocWithSameParent(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	doc := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Document with Same Parent",
		Slug: "doc-same-parent", URLPath: "/doc-same-parent", UpdatedByID: &admin.ID})
	resp := c.put(fmt.Sprintf("/api/docs/%d", doc.ID), map[string]any{"parent_id": doc.ID}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "Cannot set a document as its own parent")
}

func TestUpdateDocWithCircularParent(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	parent := docsEmpty(env, home, "Parent Document", "circular-parent", "/circular-parent", false)
	child := env.insertDoc(&store.Doc{ParentID: &parent.ID, Title: "Child Document", Slug: "circular-child",
		URLPath: "/circular-parent/circular-child", UpdatedByID: &admin.ID})
	resp := c.put(fmt.Sprintf("/api/docs/%d", parent.ID), map[string]any{"parent_id": child.ID}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "Cannot set a document as a child of its own descendant")
}

func TestUpdateHomePageSlugForbidden(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	resp := c.put(fmt.Sprintf("/api/docs/%d", home.ID), map[string]any{"slug": "new-slug"}).
		expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "Cannot move or rename the home page")
}

func TestUpdateHomePageParentForbidden(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	other := docsEmpty(env, home, "Other Doc", "other", "/other", true)
	resp := c.put(fmt.Sprintf("/api/docs/%d", home.ID), map[string]any{"parent_id": other.ID}).
		expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "Cannot move or rename the home page")
}

func TestUpdateHomePageContentAllowed(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	data := c.put(fmt.Sprintf("/api/docs/%d", home.ID), map[string]any{"title": "Welcome Home", "markdown": "# Hello"}).
		expectStatus(http.StatusOK).Object()
	if data["title"] != "Welcome Home" || data["markdown"] != "# Hello" {
		t.Fatalf("unexpected document %v", data)
	}
}

// docsTestMove creates three documents with orders 99, 100 and 98, moves
// one of them and checks that the documents are reordered 3, 2, 1.
func docsTestMove(t *testing.T, prefix, direction string, moved int) {
	env := newTestEnv(t)
	home := env.createHome()
	var docs []*store.Doc
	for i, order := range []int{99, 100, 98} {
		slug := fmt.Sprintf("%s-%d", prefix, i+1)
		docs = append(docs, env.insertDoc(&store.Doc{ParentID: &home.ID, Title: fmt.Sprintf("Doc %d", i+1),
			Slug: slug, URLPath: "/" + slug, Order: order}))
	}
	c := env.client().loginAs(env.admin())
	c.post(fmt.Sprintf("/api/docs/%d/move?direction=%s", docs[moved].ID, direction), nil).
		expectStatus(http.StatusNoContent)
	for i, want := range []int{2, 1, 0} {
		if got := env.reloadDoc(docs[i].ID).Order; got != want {
			t.Fatalf("doc %d order %d, want %d", i+1, got, want)
		}
	}
}

func TestMoveDocUp(t *testing.T) { docsTestMove(t, "move-doc", "up", 1) }

func TestMoveDocDown(t *testing.T) { docsTestMove(t, "move-down-doc", "down", 0) }

func TestMoveDocInvalidID(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/docs/9999/move?direction=up", nil).expectStatus(http.StatusNotFound)
	docsExpectDetail(t, resp, "Document not found")
}

func TestMoveDocUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.viewer())
	home := env.createHome()
	doc := docsEmpty(env, home, "Unauthorized Move Document", "unauthorized-move", "/unauthorized-move", false)
	resp := c.post(fmt.Sprintf("/api/docs/%d/move?direction=up", doc.ID), nil).expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "You do not have permission to edit this document")
}

func TestMoveHomePageForbidden(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	resp := c.post(fmt.Sprintf("/api/docs/%d/move?direction=up", home.ID), nil).expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "Cannot move the home page")
}

func TestRestoreDocRevision(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	doc := env.insertDoc(&store.Doc{Title: "Document to Restore", Slug: "doc-to-restore", URLPath: "/doc-to-restore",
		Markdown: "Initial content", HTML: "<p>Initial content</p>\n", UpdatedByID: &admin.ID})
	rev := &store.Revision{DocID: doc.ID, Markdown: "First revision content",
		HTML: "<p>First revision content</p>\n", CreatedByID: &admin.ID}
	if err := env.db.CreateRevision(t.Context(), rev); err != nil {
		t.Fatal(err)
	}
	c.post(fmt.Sprintf("/api/docs/%d/restore_revision?revision_id=%d", doc.ID, rev.ID), nil).
		expectStatus(http.StatusNoContent)
	doc = env.reloadDoc(doc.ID)
	if doc.Markdown != "First revision content" || doc.HTML != "<p>First revision content</p>\n" {
		t.Fatalf("not restored: %q %q", doc.Markdown, doc.HTML)
	}
	if n := docsRevisionCount(t, env, doc.ID); n != 2 {
		t.Fatalf("%d revisions, want 2", n)
	}
}

func TestRestoreDocRevisionInvalidID(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/docs/9999/restore_revision?revision_id=1", nil).expectStatus(http.StatusNotFound)
	docsExpectDetail(t, resp, "Document not found")
}

func TestRestoreDocRevisionInvalidRevision(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	doc := env.insertDoc(&store.Doc{Title: "Document with Invalid Revision", Slug: "doc-invalid-rev",
		URLPath: "/doc-invalid-rev", UpdatedByID: &admin.ID})
	resp := c.post(fmt.Sprintf("/api/docs/%d/restore_revision?revision_id=9999", doc.ID), nil).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "Revision not found")
}

func TestRestoreDocRevisionUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	viewer := env.viewer()
	c := env.client().loginAs(viewer)
	doc := docsEmpty(env, nil, "Unauthorized Restore Document", "unauthorized-restore", "/unauthorized-restore", false)
	rev := &store.Revision{DocID: doc.ID, Markdown: "Unauthorized revision content",
		HTML: "<p>Unauthorized revision content</p>\n", CreatedByID: &viewer.ID}
	if err := env.db.CreateRevision(t.Context(), rev); err != nil {
		t.Fatal(err)
	}
	resp := c.post(fmt.Sprintf("/api/docs/%d/restore_revision?revision_id=%d", doc.ID, rev.ID), nil).
		expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "You do not have permission to edit this document")
}

func TestDeleteDoc(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client().loginAs(admin)
	home := env.createHome()
	doc := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Document to Delete", Slug: "doc-to-delete",
		URLPath: "/doc-to-delete", UpdatedByID: &admin.ID})
	c.delete(fmt.Sprintf("/api/docs/%d", doc.ID)).expectStatus(http.StatusNoContent)
	if _, err := env.db.DocByID(t.Context(), doc.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("document still exists (err %v)", err)
	}
}

func TestDeleteNonexistentDoc(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.delete("/api/docs/9999").expectStatus(http.StatusNotFound)
	docsExpectDetail(t, resp, "Document not found")
}

func TestDeleteDocUnauthorized(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.viewer())
	home := env.createHome()
	doc := docsEmpty(env, home, "Unauthorized Delete Document", "unauthorized-delete", "/unauthorized-delete", false)
	resp := c.delete(fmt.Sprintf("/api/docs/%d", doc.ID)).expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "You do not have permission to delete this document")
}

func TestDeleteHomePageForbidden(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	resp := c.delete(fmt.Sprintf("/api/docs/%d", home.ID)).expectStatus(http.StatusForbidden)
	docsExpectDetail(t, resp, "Cannot delete the home page")
}

func TestSearchDocsWithShortQuery(t *testing.T) {
	env := newTestEnv(t, func(s *config.Settings) { s.DisableSearch = false })
	c := env.client().loginAs(env.admin())
	env.insertDoc(&store.Doc{Title: "aa", Slug: "search-doc-1", URLPath: "/search-doc-1",
		Markdown: "This is a test document.", HTML: "<p>This is a test document.</p>"})
	data := c.post("/api/docs/search", map[string]any{"query": "aa"}).expectStatus(http.StatusOK).Object()
	docsExpectJSON(t, data, map[string]any{"results": []any{}, "total": float64(0)})
}

func TestSearchDocs(t *testing.T) {
	env := newTestEnv(t, func(s *config.Settings) { s.DisableSearch = false })
	admin := env.admin()
	home := env.createHome()
	public := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Backups", Slug: "backups", Public: true,
		Markdown: "Copy the data folder.", HTML: "<p>Copy the data folder.</p>"})
	private := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Secrets", Slug: "secrets",
		Markdown: "Keep the data safe.", HTML: "<p>Keep the data safe.</p>"})

	data := env.client().post("/api/docs/search", map[string]any{"query": "data"}).expectStatus(http.StatusOK).Object()
	docsExpectJSON(t, data, map[string]any{"total": float64(1), "results": []any{map[string]any{
		"id": float64(public.ID), "title": "Backups", "urlpath": "/backups", "public": true,
		"text": `Copy the <em class="search-highlight">data</em> folder.`,
	}}})
	c := env.client().loginAs(admin)
	data = c.post("/api/docs/search", map[string]any{"query": "data"}).expectStatus(http.StatusOK).Object()
	if data["total"] != float64(2) {
		t.Fatalf("results %v", data)
	}

	// Edits are searchable right away
	c.put(fmt.Sprintf("/api/docs/%d", private.ID), map[string]any{"markdown": "Rotate the keys."}).
		expectStatus(http.StatusOK)
	data = c.post("/api/docs/search", map[string]any{"query": "rotate keys"}).expectStatus(http.StatusOK).Object()
	if data["total"] != float64(1) {
		t.Fatalf("results %v", data)
	}
	c.delete(fmt.Sprintf("/api/docs/%d", private.ID)).expectStatus(http.StatusNoContent)
	data = c.post("/api/docs/search", map[string]any{"query": "rotate keys"}).expectStatus(http.StatusOK).Object()
	if data["total"] != float64(0) {
		t.Fatalf("results %v", data)
	}

	data = c.post("/api/docs/reindex", nil).expectStatus(http.StatusOK).Object()
	docsExpectJSON(t, data, map[string]any{"indexed": float64(2)})
}

func TestSearchDocsDisabled(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/docs/search", map[string]any{"query": "test"}).expectStatus(http.StatusServiceUnavailable)
	docsExpectDetail(t, resp, "Search functionality is disabled")
}

func TestReindexDocsDisabled(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	resp := c.post("/api/docs/reindex", nil).expectStatus(http.StatusServiceUnavailable)
	docsExpectDetail(t, resp, "Search functionality is disabled")
}

func TestReindexDocsForbidden(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	c := env.client()
	c.post("/api/docs/reindex", nil).expectStatus(http.StatusUnauthorized)
	c.loginAs(user)
	c.post("/api/docs/reindex", nil).expectStatus(http.StatusForbidden)
}

func TestGetDocMarkdown(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	doc := env.insertDoc(&store.Doc{Title: "Test Document", Slug: "test-doc", URLPath: "/test-doc",
		Public: true, Markdown: "This is the content."})
	resp := c.get(doc.URLPath + ".md").expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	if resp.Text() != "# Test Document\n\nThis is the content." {
		t.Fatalf("unexpected text %q", resp.Text())
	}
}

func TestGetDocMarkdownWithChildren(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	parent := env.insertDoc(&store.Doc{Title: "Parent Document", Slug: "parent", URLPath: "/parent",
		Public: true, Markdown: "Parent content."})
	docsEmpty(env, parent, "Child One", "child-one", "/parent/child-one", true)
	docsEmpty(env, parent, "Child Two", "child-two", "/parent/child-two", true)
	text := c.get("/parent.md").expectStatus(http.StatusOK).Text()
	for _, s := range []string{
		"# Parent Document\n",
		"- [Child One](/parent/child-one)",
		"- [Child Two](/parent/child-two)",
		"Parent content.",
	} {
		if !strings.Contains(text, s) {
			t.Fatalf("%q doesn't contain %q", text, s)
		}
	}
}

func TestGetDocMarkdownNotFound(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	c.get("/non-existent.md").expectStatus(http.StatusNotFound)
}

func TestGetDocMarkdownPrivateAnonymous(t *testing.T) {
	env := newTestEnv(t)
	docsEmpty(env, nil, "Private Document", "private-doc", "/private-doc", false)
	env.client().get("/private-doc.md").expectStatus(http.StatusNotFound)
}

func TestGetDocMarkdownPublicAnonymous(t *testing.T) {
	env := newTestEnv(t)
	env.insertDoc(&store.Doc{Title: "Public Document", Slug: "public-doc", URLPath: "/public-doc",
		Public: true, Markdown: "Public content."})
	text := env.client().get("/public-doc.md").expectStatus(http.StatusOK).Text()
	if !strings.Contains(text, "# Public Document") || !strings.Contains(text, "Public content.") {
		t.Fatalf("unexpected text %q", text)
	}
}

func TestCreateDocWithReservedSlug(t *testing.T) {
	for _, slug := range []string{"_share", "_admin", "_static", "api"} {
		t.Run(slug, func(t *testing.T) {
			env := newTestEnv(t)
			c := env.client().loginAs(env.admin())
			home := env.createHome()
			resp := c.post("/api/docs/", map[string]any{"title": "Reserved", "slug": slug, "parent_id": home.ID}).
				expectStatus(http.StatusBadRequest)
			docsExpectDetailContains(t, resp, "reserved")

			// The slugs are fine below the top level
			section := c.post("/api/docs/", map[string]any{"title": "Section", "slug": "section", "parent_id": home.ID}).
				expectStatus(http.StatusCreated).Object()
			nested := c.post("/api/docs/", map[string]any{"title": "Nested", "slug": slug, "parent_id": section["id"]}).
				expectStatus(http.StatusCreated).Object()
			if nested["urlpath"] != "/section/"+slug {
				t.Fatalf("urlpath %v", nested["urlpath"])
			}
		})
	}
}

func TestUpdateDocWithReservedSlug(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	section := docsEmpty(env, home, "Section", "section", "/section", true)
	nested := docsEmpty(env, section, "Nested", "_nested", "/section/_nested", true)
	resp := c.put(fmt.Sprintf("/api/docs/%d", section.ID), map[string]any{"slug": "_share"}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetailContains(t, resp, "reserved")
	resp = c.put(fmt.Sprintf("/api/docs/%d", nested.ID), map[string]any{"parent_id": home.ID}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetailContains(t, resp, "reserved")
	if got := env.reloadDoc(section.ID).URLPath; got != "/section" {
		t.Fatalf("section urlpath %q", got)
	}
	if got := env.reloadDoc(nested.ID).URLPath; got != "/section/_nested" {
		t.Fatalf("nested urlpath %q", got)
	}

	// Renaming a nested document to a reserved slug is fine
	data := c.put(fmt.Sprintf("/api/docs/%d", nested.ID), map[string]any{"slug": "api"}).
		expectStatus(http.StatusOK).Object()
	if data["urlpath"] != "/section/api" {
		t.Fatalf("urlpath %v", data["urlpath"])
	}
}

func TestUpdateDocWithExistingSlug(t *testing.T) {
	env := newTestEnv(t)
	c := env.client().loginAs(env.admin())
	home := env.createHome()
	existing := docsEmpty(env, home, "Existing", "existing", "/existing", true)
	section := docsEmpty(env, home, "Section", "section", "/section", true)
	nested := docsEmpty(env, section, "Nested", "existing", "/section/existing", true)
	resp := c.put(fmt.Sprintf("/api/docs/%d", section.ID), map[string]any{"slug": "existing"}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "A sibling document with slug 'existing' already exists")
	resp = c.put(fmt.Sprintf("/api/docs/%d", nested.ID), map[string]any{"parent_id": home.ID}).
		expectStatus(http.StatusBadRequest)
	docsExpectDetail(t, resp, "A sibling document with slug 'existing' already exists")
	n := env.reloadDoc(nested.ID)
	if n.ParentID == nil || *n.ParentID != section.ID || n.URLPath != "/section/existing" {
		t.Fatalf("nested document changed: parent %v, urlpath %q", n.ParentID, n.URLPath)
	}

	// Keeping a document's own slug is fine
	c.put(fmt.Sprintf("/api/docs/%d", existing.ID), map[string]any{"slug": "existing", "parent_id": home.ID}).
		expectStatus(http.StatusOK)
}
