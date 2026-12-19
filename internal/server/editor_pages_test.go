package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

// editorPagesDocs creates the documents of the editor page tests.
func editorPagesDocs(env *testEnv) map[string]*store.Doc {
	home := env.insertDoc(&store.Doc{Title: "Home", Public: true, Markdown: "Welcome", HTML: "<p>Welcome</p>"})
	guide := env.insertDoc(&store.Doc{
		ParentID: &home.ID, Title: "Guide", Slug: "guide", Public: false,
		Markdown: "\nStarts with a blank line & <b>",
		HTML:     "<p>Starts with a blank line &amp; &lt;b&gt;</p>",
	})
	child := env.insertDoc(&store.Doc{ParentID: &guide.ID, Title: "Child", Slug: "child", Public: false})
	other := env.insertDoc(&store.Doc{ParentID: &home.ID, Title: "Other", Slug: "other", Public: true})
	return map[string]*store.Doc{"home": home, "guide": guide, "child": child, "other": other}
}

func TestEditorPagesRequireEditor(t *testing.T) {
	for _, path := range []string{"/_new", "/_edit/1"} {
		t.Run(path, func(t *testing.T) {
			env := newTestEnv(t)
			viewer := env.viewer()
			c := env.client()
			c.get(path, noRedirect).expectStatus(http.StatusSeeOther)
			c.loginAs(viewer).get(path).expectStatus(http.StatusForbidden)
		})
	}
}

func TestNewDocPage(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	docs := editorPagesDocs(env)
	resp := env.client().loginAs(user).get(fmt.Sprintf("/_new?parent=%d", docs["guide"].ID))
	html := resp.expectStatus(http.StatusOK).Text()
	assertContains(t, html, `<meta name="gnotus-cache" content="no" data-page-meta>`)
	// The options are indented with non-breaking spaces
	want := fmt.Sprintf(`<option value="%d" data-public="false" selected>`, docs["guide"].ID) +
		strings.Repeat("\u00a0", 3) + "Guide</option>"
	if !strings.Contains(html, want) {
		t.Fatalf("response doesn't contain %q:\n%s", want, html)
	}
	// Children are indented under their parents
	if !strings.Contains(html, strings.Repeat("\u00a0", 6)+"Child</option>") {
		t.Fatalf("child not indented:\n%s", html)
	}
	assertContains(t, html, fmt.Sprintf(`<option value="%d" data-public="true">Home</option>`, docs["home"].ID))
}

func TestEditDocPage(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	docs := editorPagesDocs(env)
	upload := &store.Upload{Filename: "pic.png", ContentType: "image/png", Size: 1, StoragePath: "pic.png",
		DocID: &docs["guide"].ID}
	if err := env.db.CreateUpload(t.Context(), upload); err != nil {
		t.Fatal(err)
	}
	resp := env.client().loginAs(user).get(fmt.Sprintf("/_edit/%d", docs["guide"].ID))
	html := resp.expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<title>Editing Guide - Gnotus</title>")
	assertContains(t, html, `<meta name="gnotus-cache" content="no" data-page-meta>`)
	// The Markdown is escaped, and its leading newline survives the HTML parser
	if !strings.Contains(html, ">\n\nStarts with a blank line &amp; &lt;b&gt;</textarea>") {
		t.Fatalf("the Markdown isn't in the textarea with its leading newline:\n%s", html)
	}
	// The current preview is the document's HTML
	assertContains(t, html, "<p>Starts with a blank line &amp; &lt;b&gt;</p>")
	assertContains(t, html, `value="guide"`)
	assertNotContains(t, html, "data-home")
	assertContains(t, html, `data-action="move-doc"`)
	// The document can't be moved under itself or its descendants
	assertNotContains(t, html, fmt.Sprintf(`<option value="%d"`, docs["guide"].ID))
	assertNotContains(t, html, fmt.Sprintf(`<option value="%d"`, docs["child"].ID))
	assertContains(t, html, fmt.Sprintf(`<option value="%d" data-public="true" selected>Home</option>`, docs["home"].ID))
	assertContains(t, html, fmt.Sprintf(`<option value="%d"`, docs["other"].ID))
	assertContains(t, html, "Attachments (1)")
	assertContains(t, html, `data-filename="pic.png"`)
	assertContains(t, html, `data-image="true"`)
}

func TestEditHomePage(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	docs := editorPagesDocs(env)
	resp := env.client().loginAs(user).get(fmt.Sprintf("/_edit/%d", docs["home"].ID))
	html := resp.expectStatus(http.StatusOK).Text()
	assertContains(t, html, "data-home")
	assertNotContains(t, html, `name="slug"`)
	assertNotContains(t, html, `name="parent_id"`)
	assertNotContains(t, html, `data-action="move-doc"`)
	assertNotContains(t, html, `data-action="delete-doc"`)
}

func TestNewDocPageInvalidParent(t *testing.T) {
	env := newTestEnv(t)
	user := env.user()
	editorPagesDocs(env)
	html := env.client().loginAs(user).get("/_new?parent=abc").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "disabled selected>Select a parent document</option>")
	if n := strings.Count(html, " selected>"); n != 1 {
		t.Fatalf(`" selected>" appears %d times`, n)
	}
}

func TestEditDocPageNotFound(t *testing.T) {
	for _, path := range []string{"/_edit/999", "/_edit/abc"} {
		t.Run(path, func(t *testing.T) {
			env := newTestEnv(t)
			resp := env.client().loginAs(env.user()).get(path).expectStatus(http.StatusNotFound)
			if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
				t.Fatalf("content type %q", ct)
			}
		})
	}
}

func TestAttachmentsPartial(t *testing.T) {
	env := newTestEnv(t)
	user, viewer := env.user(), env.viewer()
	docs := editorPagesDocs(env)
	path := fmt.Sprintf("/_partial/attachments/%d", docs["guide"].ID)
	c := env.client()
	c.get(path).expectStatus(http.StatusForbidden)
	c.loginAs(viewer).get(path).expectStatus(http.StatusForbidden)
	html := c.loginAs(user).get(path).expectStatus(http.StatusOK).Text()
	assertContains(t, html, "Attachments (0)")
	assertContains(t, html, "No attachments yet.")
}

func TestPreview(t *testing.T) {
	env := newTestEnv(t)
	user, viewer := env.user(), env.viewer()
	body := map[string]any{"markdown": "# Title\n\n<script>alert(1)</script>Hi"}
	c := env.client()
	c.post("/api/docs/preview", body).expectStatus(http.StatusUnauthorized)
	c.loginAs(viewer).post("/api/docs/preview", body).expectStatus(http.StatusForbidden)
	resp := c.loginAs(user).post("/api/docs/preview", body).expectStatus(http.StatusOK)
	html, _ := resp.Object()["html"].(string)
	if !strings.Contains(html, `<h1 id="section-title">Title<a class="heading-anchor"`) {
		t.Fatalf("heading not rendered: %s", html)
	}
	if strings.Contains(html, "<script>") {
		t.Fatalf("script not removed: %s", html)
	}
}
