package server

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/markdown"
	"github.com/merlinz01/gnotus/internal/store"
)

var pagesOutlineVersionRE = regexp.MustCompile(`(?:data-outline-version|name="gnotus-outline-version" content)="(\w+)"`)

func pagesOutlineVersion(t *testing.T, html string) string {
	t.Helper()
	m := pagesOutlineVersionRE.FindStringSubmatch(html)
	if m == nil {
		t.Fatalf("no outline version in:\n%s", truncate([]byte(html), 4000))
	}
	return m[1]
}

// pagesDocs are the documents of the Python tests' docs fixture.
type pagesDocs struct {
	home, guide, publicChild, privateChild *store.Doc
}

func pagesCreateDocs(env *testEnv) *pagesDocs {
	home := env.insertDoc(&store.Doc{Title: "Home", Public: true, HTML: "<p>Welcome to the docs</p>"})
	guide := env.insertDoc(&store.Doc{
		ParentID: &home.ID, Title: "Guide <b>", Slug: "guide", URLPath: "/guide", Public: true,
		Subtitles: []store.Subtitle{{Title: "Intro", Hash: "section-intro"}},
		HTML:      `<h2 id="section-intro">Intro</h2><p>Hello world</p>`,
	})
	publicChild := env.insertDoc(&store.Doc{
		ParentID: &guide.ID, Title: "Public Child", Slug: "public-child",
		URLPath: "/guide/public-child", Public: true, HTML: "<p>Public child</p>",
	})
	privateChild := env.insertDoc(&store.Doc{
		ParentID: &guide.ID, Title: "Private Child", Slug: "private-child",
		URLPath: "/guide/private-child", Public: false, HTML: "<p>Secret</p>",
	})
	return &pagesDocs{home, guide, publicChild, privateChild}
}

func pagesExpectHeader(t *testing.T, resp *testResponse, name, want string) {
	t.Helper()
	if got := resp.Header.Get(name); got != want {
		t.Fatalf("header %s is %q, want %q", name, got, want)
	}
}

func TestDocPage(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	resp := env.client().get("/guide").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "Content-Type", "text/html; charset=utf-8")
	pagesExpectHeader(t, resp, "Cache-Control", "private, no-cache")
	if resp.Header.Get("ETag") == "" {
		t.Fatal("no ETag")
	}
	html := resp.Text()
	// Titles are escaped, while the document content is not
	assertContains(t, html, "<title>Guide &lt;b&gt; - Gnotus</title>")
	assertContains(t, html, `<h2 id="section-intro">Intro</h2>`)
	// The page includes the layout, table of contents and breadcrumbs
	assertContains(t, html, `id="sidebar"`)
	assertContains(t, html, `<a href="#section-intro">Intro</a>`)
	assertContains(t, html, `<li><a href="/">Home</a></li>`)
	assertContains(t, html, `<link rel="canonical" href="`+env.settings.BaseURL+`/guide" data-page-meta>`)
	assertContains(t, html, `content="Intro Hello world" data-page-meta`)
	assertContains(t, html, `name="gnotus-partial-etag" content="&#34;`)
	assertContains(t, html, "/_static/gnotus.css?v=")
	assertContains(t, html, "/_static/app.js?v=")
	// The copy button fetches the document's Markdown version
	assertContains(t, html, `data-action="copy-markdown"`)
	assertContains(t, html, `data-url="/guide.md"`)
	// Public docs are indexable
	assertNotContains(t, html, `name="robots"`)
}

func TestDocPageSummary(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	c := env.client()
	guide := docs.guide
	if guide.Summary != nil {
		t.Fatalf("summary is %q", *guide.Summary)
	}
	resp := c.get("/guide")
	assertContains(t, resp.Text(), `content="Intro Hello world" data-page-meta`)
	guide = env.reloadDoc(guide.ID)
	if guide.Summary == nil || *guide.Summary != "Intro Hello world" {
		t.Fatalf("summary is %v", guide.Summary)
	}

	guide.Markdown = "New *content*"
	updateContent(guide)
	if guide.Summary == nil || *guide.Summary != "New content" {
		t.Fatalf("summary is %v", guide.Summary)
	}
	if err := env.db.SaveDoc(t.Context(), guide); err != nil {
		t.Fatal(err)
	}
	resp = c.get("/guide")
	assertContains(t, resp.Text(), `content="New content" data-page-meta`)
}

func TestDocPagePartial(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	resp := env.client().get("/guide?_partial=1").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "X-Gnotus-Partial", "1")
	pagesExpectHeader(t, resp, "X-Robots-Tag", "noindex")
	html := resp.Text()
	assertContains(t, html, "<title>Guide &lt;b&gt; - Gnotus</title>")
	assertContains(t, html, `<main id="main">`)
	assertContains(t, html, `<meta name="gnotus-user" content="">`)
	assertContains(t, html, `name="gnotus-outline-version"`)
	assertContains(t, html, `<h2 id="section-intro">Intro</h2>`)
	assertNotContains(t, html, `id="sidebar"`)
	assertNotContains(t, html, "/_static/app.js")
}

func TestDocPagePartialEtagMatchesFullPage(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	partial := c.get("/guide?_partial=1")
	page := c.get("/guide")
	etag := strings.ReplaceAll(partial.Header.Get("ETag"), `"`, "&#34;")
	assertContains(t, page.Text(), `name="gnotus-partial-etag" content="`+etag+`"`)
}

func TestDocPageNotModified(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	etag := c.get("/guide?_partial=1").Header.Get("ETag")
	resp := c.get("/guide?_partial=1", withHeader("If-None-Match", etag)).expectStatus(http.StatusNotModified)
	pagesExpectHeader(t, resp, "ETag", etag)
	if len(resp.Body) != 0 {
		t.Fatalf("body %q", resp.Body)
	}
	// Weak validators and suffixes added by compressing proxies still match
	weak := "W/" + etag[:len(etag)-1] + `-gzip"`
	c.get("/guide?_partial=1", withHeader("If-None-Match", weak)).expectStatus(http.StatusNotModified)
}

func TestDocPageModified(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	c := env.client()
	etag := c.get("/guide?_partial=1").Header.Get("ETag")
	docs.guide.HTML = "<p>Changed</p>"
	if err := env.db.SaveDoc(t.Context(), docs.guide); err != nil {
		t.Fatal(err)
	}
	resp := c.get("/guide?_partial=1", withHeader("If-None-Match", etag)).expectStatus(http.StatusOK)
	assertContains(t, resp.Text(), "<p>Changed</p>")
	if resp.Header.Get("ETag") == etag {
		t.Fatal("ETag didn't change")
	}
}

func TestDocPageHidesPrivateDocs(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	resp := c.get("/guide")
	assertContains(t, resp.Text(), "Public Child")
	assertNotContains(t, resp.Text(), "Private Child")
	resp = c.get("/guide/private-child").expectStatus(http.StatusNotFound)
	assertNotContains(t, resp.Text(), "Secret")
}

func TestDocPagePrivateDocLoggedIn(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	viewer := env.viewer()
	c := env.client().loginAs(viewer)
	resp := c.get("/guide")
	assertContains(t, resp.Text(), "Private Child")
	resp = c.get("/guide/private-child").expectStatus(http.StatusOK)
	html := resp.Text()
	assertContains(t, html, "<p>Secret</p>")
	assertContains(t, html, `<meta name="robots" content="noindex" data-page-meta>`)
	assertContains(t, html, "Private</span>")
	assertContains(t, html, fmt.Sprintf(`data-user-id="%d"`, viewer.ID))
	// Viewers can't edit
	assertNotContains(t, html, fmt.Sprintf("/_edit/%d", docs.privateChild.ID))
	assertNotContains(t, html, `id="share_dialog"`)
}

func TestDocPageEditorActions(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	c := env.client().loginAs(env.user())
	html := c.get("/guide").Text()
	id := docs.guide.ID
	assertContains(t, html, fmt.Sprintf(`href="/_edit/%d"`, id))
	assertContains(t, html, fmt.Sprintf(`href="/_new?parent=%d"`, id))
	assertContains(t, html, fmt.Sprintf(`id="share_dialog" class="modal" data-doc-id="%d"`, id))
	assertContains(t, html, `href="/_admin"`)
	assertContains(t, html, "Logged in as <i>user</i>")
}

func TestDocPageNotFound(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	resp := c.get("/does/not/exist").expectStatus(http.StatusNotFound)
	html := resp.Text()
	assertContains(t, html, "<title>Not Found - Gnotus</title>")
	assertContains(t, html, `<meta name="robots" content="noindex" data-page-meta>`)
	// Error pages aren't cached by the client
	assertContains(t, html, `<meta name="gnotus-partial-etag" content="">`)
	resp = c.get("/does/not/exist?_partial=1").expectStatus(http.StatusNotFound)
	pagesExpectHeader(t, resp, "X-Gnotus-Partial", "1")
}

func TestDocPageTrailingSlash(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	resp := c.get("/guide/?_partial=1", noRedirect).expectStatus(http.StatusPermanentRedirect)
	pagesExpectHeader(t, resp, "Location", "/guide?_partial=1")
	// Leading slashes would make the target a URL of another site
	resp = c.get("//evil.example/", noRedirect).expectStatus(http.StatusPermanentRedirect)
	pagesExpectHeader(t, resp, "Location", "/evil.example")
}

func TestHeadRequests(t *testing.T) {
	for _, path := range []string{"/", "/guide", "/guide.md", "/_login", "/_admin", "/_static/app.js"} {
		t.Run(path, func(t *testing.T) {
			env := newTestEnv(t)
			pagesCreateDocs(env)
			c := env.client()
			get := c.get(path, noRedirect)
			head := c.do(http.MethodHead, path, nil, noRedirect)
			if head.StatusCode != get.StatusCode {
				t.Fatalf("HEAD status %d, GET status %d", head.StatusCode, get.StatusCode)
			}
			for _, name := range []string{"Content-Type", "Location"} {
				if head.Header.Get(name) != get.Header.Get(name) {
					t.Fatalf("HEAD %s %q, GET %s %q", name, head.Header.Get(name), name, get.Header.Get(name))
				}
			}
			if len(head.Body) != 0 {
				t.Fatalf("HEAD body %q", truncate(head.Body, 200))
			}
		})
	}
}

func TestDocMarkdown(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	admin := env.admin()
	c := env.client()
	resp := c.get("/guide.md").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "Content-Type", "text/plain; charset=utf-8")
	if want := "# Guide <b>\n\n- [Public Child](/guide/public-child)\n\n"; resp.Text() != want {
		t.Fatalf("Markdown is %q, want %q", resp.Text(), want)
	}
	c.get("/guide/private-child.md").expectStatus(http.StatusNotFound)
	c.get("/missing.md").expectStatus(http.StatusNotFound)
	c.loginAs(admin)
	resp = c.get("/guide/private-child.md").expectStatus(http.StatusOK)
	if !strings.HasPrefix(resp.Text(), "# Private Child\n") {
		t.Fatalf("Markdown is %q", resp.Text())
	}
	resp = c.get("/guide.md")
	if !strings.Contains(resp.Text(), "- [Private Child](/guide/private-child)") {
		t.Fatalf("Markdown is %q", resp.Text())
	}
}

func TestDocPageSidebar(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	html := c.get("/guide/public-child").Text()
	assertContains(t, html, `<details class="sidebar-node" open>`)
	assertContains(t, html, `class="sidebar-link sidebar-link-leaf active"`)
	assertContains(t, html, `href="/_login"`)
	html = c.get("/").Text()
	assertContains(t, html, `<details class="sidebar-node">`)
	// The outline is cached, so check the previous page's parts don't carry over
	assertNotContains(t, html, `<details class="sidebar-node" open>`)
	assertContains(t, html, `href="/guide/public-child" class="sidebar-link sidebar-link-leaf" `)
}

func TestHomePage(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	html := env.client().get("/").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<title>Home - Gnotus</title>")
	assertContains(t, html, "<p>Welcome to the docs</p>")
	assertContains(t, html, `class="home-section-link"`)
	assertContains(t, html, `href="/guide" class="home-section-link"`)
	assertNotContains(t, html, fmt.Sprintf("/_edit/%d", docs.home.ID))
}

func TestHomePagePrivate(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	docs.home.Public = false
	if err := env.db.SaveDoc(t.Context(), docs.home); err != nil {
		t.Fatal(err)
	}
	env.srv.InvalidateCaches()
	c := env.client()
	html := c.get("/").expectStatus(http.StatusOK).Text()
	assertNotContains(t, html, "Welcome to the docs")
	assertContains(t, html, `<h1 class="home-title">Gnotus</h1>`)
	c.loginAs(admin)
	html = c.get("/").Text()
	assertContains(t, html, "Welcome to the docs")
	assertContains(t, html, fmt.Sprintf("/_edit/%d", docs.home.ID))
}

func TestHomePageEmpty(t *testing.T) {
	env := newTestEnv(t)
	html := env.client().get("/").expectStatus(http.StatusOK).Text()
	assertContains(t, html, `<h1 class="home-title">Gnotus</h1>`)
}

func TestSiteConfig(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	ctx := t.Context()
	for k, v := range map[string]string{
		"site_name":       "My <Docs>",
		"primary_color":   "#123456",
		"secondary_color": "red; background: url(x)",
	} {
		if err := env.db.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	html := env.client().get("/guide").Text()
	assertContains(t, html, "<title>Guide &lt;b&gt; - My &lt;Docs&gt;</title>")
	assertContains(t, html, "--gnotus-primary: #123456")
	assertNotContains(t, html, "--gnotus-secondary:")
	assertNotContains(t, html, "url(x)")
}

func TestSidebarStateCookie(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	assertContains(t, c.get("/").Text(), `data-sidebar="closed"`)
	c.setCookie("sidebar_open", "1")
	assertContains(t, c.get("/").Text(), `data-sidebar="open"`)
}

func TestSidebarPartial(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	c := env.client()
	resp := c.get("/_partial/sidebar?path=/guide").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "X-Gnotus-Partial", "1")
	html := resp.Text()
	if !strings.HasPrefix(html, `<div class="sidebar"`) {
		t.Fatalf("sidebar starts with %q", truncate(resp.Body, 100))
	}
	assertContains(t, html, `href="/guide" class="sidebar-link active"`)
	version := pagesOutlineVersion(t, c.get("/guide?_partial=1").Text())
	if pagesOutlineVersion(t, html) != version {
		t.Fatal("sidebar and page outline versions differ")
	}

	env.insertDoc(&store.Doc{ParentID: &docs.home.ID, Title: "New Doc", Slug: "new-doc",
		URLPath: "/new-doc", Public: true})
	// Changed outside the API, which would forget the cached tree
	env.srv.InvalidateCaches()
	html = c.get("/_partial/sidebar").Text()
	assertContains(t, html, "New Doc")
	newVersion := pagesOutlineVersion(t, html)
	if newVersion == version {
		t.Fatal("outline version didn't change")
	}

	// Logging in changes the sidebar too
	c.loginAs(admin)
	html = c.get("/_partial/sidebar").Text()
	assertContains(t, html, "Logged in as")
	if pagesOutlineVersion(t, html) == newVersion {
		t.Fatal("outline version didn't change after logging in")
	}
}

func TestSidebarAfterAPIChange(t *testing.T) {
	for _, change := range []string{"create", "update", "move", "delete"} {
		t.Run(change, func(t *testing.T) {
			env := newTestEnv(t)
			docs := pagesCreateDocs(env)
			c := env.client().loginAs(env.admin())
			before := c.get("/_partial/sidebar").Text()
			childID := docs.publicChild.ID
			var resp *testResponse
			switch change {
			case "create":
				resp = c.post("/api/docs", map[string]any{
					"title": "Brand New", "slug": "brand-new", "parent_id": docs.home.ID,
				})
			case "update":
				resp = c.put(fmt.Sprintf("/api/docs/%d", childID), map[string]any{"title": "Renamed"})
			case "move":
				resp = c.post(fmt.Sprintf("/api/docs/%d/move?direction=up", childID), nil)
			default:
				resp = c.delete(fmt.Sprintf("/api/docs/%d", childID))
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				t.Fatalf("status %d: %s", resp.StatusCode, resp.Body)
			}
			after := c.get("/_partial/sidebar").Text()
			if pagesOutlineVersion(t, after) == pagesOutlineVersion(t, before) {
				t.Fatal("outline version didn't change")
			}
			if change == "create" {
				assertContains(t, after, "Brand New")
				c.loginAs(nil)
				// Not public, so not shown to anonymous users
				assertNotContains(t, c.get("/_partial/sidebar").Text(), "Brand New")
			}
		})
	}
}

func TestSharedDocPage(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	link := &store.ShareLink{Token: "token123", DocID: docs.privateChild.ID, CreatedByID: &admin.ID}
	if err := env.db.CreateShareLink(t.Context(), link); err != nil {
		t.Fatal(err)
	}
	html := env.client().get("/_share/token123").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<p>Secret</p>")
	assertContains(t, html, "Shared via link")
	// The public parents are shown, even though the document is private
	assertContains(t, html, `<li><a href="/guide">Guide &lt;b&gt;</a></li>`)
	assertContains(t, html, `<meta name="robots" content="noindex" data-page-meta>`)
	link, err := env.db.ShareLinkByID(t.Context(), link.ID)
	if err != nil {
		t.Fatal(err)
	}
	if link.AccessCount != 1 {
		t.Fatalf("access count %d", link.AccessCount)
	}
}

func TestSharedDocPageChildren(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	secret := docs.privateChild
	for _, g := range []struct {
		title  string
		public bool
	}{{"Open Grandchild", true}, {"Hidden Grandchild", false}} {
		slug := strings.ReplaceAll(strings.ToLower(g.title), " ", "-")
		env.insertDoc(&store.Doc{ParentID: &secret.ID, Title: g.title, Slug: slug,
			URLPath: secret.URLPath + "/" + slug, Public: g.public})
	}
	if err := env.db.CreateShareLink(t.Context(), &store.ShareLink{
		Token: "token123", DocID: secret.ID, CreatedByID: &admin.ID,
	}); err != nil {
		t.Fatal(err)
	}
	html := env.client().get("/_share/token123").Text()
	assertContains(t, html, "Open Grandchild")
	assertNotContains(t, html, "Hidden Grandchild")
}

func TestPrivateParentHidden(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	secret := docs.privateChild
	env.insertDoc(&store.Doc{ParentID: &secret.ID, Title: "Public Grandchild",
		Slug: "public-grandchild", URLPath: secret.URLPath + "/public-grandchild",
		Public: true, HTML: "<p>Out in the open</p>"})
	c := env.client()
	html := c.get("/guide/private-child/public-grandchild").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<p>Out in the open</p>")
	assertNotContains(t, html, "Private Child")
	// The page can't be reached from the home page, so it isn't in the sidebar
	assertNotContains(t, html, `href="/guide/private-child/public-grandchild"`)
	c.loginAs(admin)
	html = c.get("/guide/private-child/public-grandchild").Text()
	assertContains(t, html, `<li><a href="/guide/private-child">Private Child</a></li>`)
}

func TestPrivateHomePage(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	docs.home.Public = false
	if err := env.db.SaveDoc(t.Context(), docs.home); err != nil {
		t.Fatal(err)
	}
	env.srv.InvalidateCaches()
	c := env.client()
	html := c.get("/").Text()
	assertNotContains(t, html, "Welcome to the docs")
	assertNotContains(t, html, `href="/guide"`)
	// Public documents can still be visited directly
	c.get("/guide").expectStatus(http.StatusOK)
	c.loginAs(admin)
	html = c.get("/").Text()
	assertContains(t, html, "Welcome to the docs")
	assertContains(t, html, `href="/guide"`)
}

func TestSharedDocPageInvalid(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	resp := env.client().get("/_share/nope").expectStatus(http.StatusNotFound)
	assertContains(t, resp.Text(), "This share link is invalid or has been revoked.")
}

func TestSharedDocPageExpired(t *testing.T) {
	env := newTestEnv(t)
	docs := pagesCreateDocs(env)
	admin := env.admin()
	expires := time.Now().UTC().Add(-24 * time.Hour)
	if err := env.db.CreateShareLink(t.Context(), &store.ShareLink{
		Token: "expired", DocID: docs.privateChild.ID, CreatedByID: &admin.ID, ExpiresAt: &expires,
	}); err != nil {
		t.Fatal(err)
	}
	resp := env.client().get("/_share/expired").expectStatus(http.StatusGone)
	assertContains(t, resp.Text(), "This share link has expired.")
	assertNotContains(t, resp.Text(), "Secret")
}

func TestStaticAssets(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	resp := c.get("/_static/gnotus.css").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "Content-Type", "text/css; charset=utf-8")
	pagesExpectHeader(t, resp, "Cache-Control", "no-cache")
	// The imports are inlined
	if strings.Contains(resp.Text(), "\n@import") {
		t.Fatal("stylesheet has imports")
	}
	if !strings.Contains(resp.Text(), ".doc-layout") {
		t.Fatal("stylesheet is missing .doc-layout")
	}
	etag := resp.Header.Get("ETag")
	version := strings.Trim(etag, `"`)
	resp = c.get("/_static/gnotus.css?v=" + version)
	pagesExpectHeader(t, resp, "Cache-Control", "public, max-age=31536000, immutable")
	c.get("/_static/gnotus.css", withHeader("If-None-Match", etag)).expectStatus(http.StatusNotModified)

	resp = c.get("/_static/app.js").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "Content-Type", "text/javascript; charset=utf-8")

	c.get("/_static/../settings.py").expectStatus(http.StatusNotFound)
	c.get("/_static/nope.css").expectStatus(http.StatusNotFound)
}

func TestAPIPathsNotPages(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client()
	for _, path := range []string{"/api/nope", "/_partial/nope"} {
		resp := c.get(path).expectStatus(http.StatusNotFound)
		if obj := resp.Object(); len(obj) != 1 || obj["detail"] != "Not Found" {
			t.Fatalf("%s: unexpected body %s", path, resp.Body)
		}
	}
}

// TestHighlightHTML is in internal/search, where highlightHTML is defined.

func TestSummarize(t *testing.T) {
	html, _ := markdown.Render("# Intro\n\nSome text")
	if got := markdown.Summarize(html, 160); got != "Intro Some text" {
		t.Fatalf("summary is %q", got)
	}
	if got := markdown.Summarize("<p>one two three</p>", 10); got != "one two…" {
		t.Fatalf("summary is %q", got)
	}
}

func TestLoginPage(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	html := env.client().get("/_login?next=/guide").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "<title>Log in - Gnotus</title>")
	assertContains(t, html, `<form class="card card-border auth-card" data-form="login">`)
	assertContains(t, html, `<input type="hidden" name="next" value="/guide">`)
	assertContains(t, html, `<meta name="robots" content="noindex" data-page-meta>`)
}

func TestLoginPageNext(t *testing.T) {
	for _, tc := range []struct {
		next     *string
		expected string
	}{
		{nil, "/"},
		{new("/guide?x=1"), "/guide?x=1"},
		{new("https://evil.example"), "/"},
		{new("//evil.example"), "/"},
		{new(`/\evil.example`), "/"},
		{new("/\t/evil.example"), "/"},
		{new("/\n/evil.example"), "/"},
	} {
		name := "none"
		if tc.next != nil {
			name = *tc.next
		}
		t.Run(name, func(t *testing.T) {
			env := newTestEnv(t)
			admin := env.admin()
			c := env.client()
			path := "/_login"
			if tc.next != nil {
				path += "?" + url.Values{"next": {*tc.next}}.Encode()
			}
			html := c.get(path).Text()
			assertContains(t, html, `name="next" value="`+tc.expected+`"`)
			c.loginAs(admin)
			resp := c.get(path, noRedirect).expectStatus(http.StatusSeeOther)
			pagesExpectHeader(t, resp, "Location", tc.expected)
		})
	}
}

func TestLogoutPage(t *testing.T) {
	env := newTestEnv(t)
	admin := env.admin()
	c := env.client()
	html := c.get("/_logout").expectStatus(http.StatusOK).Text()
	assertContains(t, html, "You are not logged in.")
	assertNotContains(t, html, `data-init="logout"`)
	c.loginAs(admin)
	assertContains(t, c.get("/_logout").Text(), `data-init="logout"`)
	// Visiting the page doesn't log out by itself
	c.get("/api/auth/user").expectStatus(http.StatusOK)
}

func TestEmbedDocPage(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client().loginAs(env.admin())
	resp := c.get("/guide?embed=1").expectStatus(http.StatusOK)
	pagesExpectHeader(t, resp, "X-Robots-Tag", "noindex")
	html := resp.Text()
	assertContains(t, html, "<p>Hello world</p>")
	assertContains(t, html, `href="#section-intro"`)
	assertContains(t, html, "/_static/embed.js")
	// No app shell, scripts or editing actions
	assertNotContains(t, html, `class="sidebar"`)
	assertNotContains(t, html, "doc-search-modal")
	assertNotContains(t, html, "/_static/app.js")
	assertNotContains(t, html, `title="Edit document"`)
	assertNotContains(t, html, `data-action="share"`)
	// The normal page still has them
	html = c.get("/guide").Text()
	assertContains(t, html, `class="sidebar"`)
	assertContains(t, html, `title="Edit document"`)
}

func TestEmbedHomePage(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	c := env.client().loginAs(env.admin())
	html := c.get("/?embed=1").Text()
	assertContains(t, html, "<p>Welcome to the docs</p>")
	assertNotContains(t, html, `class="sidebar"`)
	assertNotContains(t, html, `title="Edit home page"`)
}

func TestEmbedMissingPage(t *testing.T) {
	env := newTestEnv(t)
	pagesCreateDocs(env)
	resp := env.client().get("/missing?embed=1").expectStatus(http.StatusNotFound)
	assertNotContains(t, resp.Text(), `class="sidebar"`)
}

func TestEmbedColorMode(t *testing.T) {
	for _, tc := range []struct{ query, mode string }{
		{"", "auto"},
		{"&theme=dark", "dark"},
		{"&theme=light", "light"},
		{"&theme=x", "auto"},
	} {
		t.Run(tc.mode+tc.query, func(t *testing.T) {
			env := newTestEnv(t)
			pagesCreateDocs(env)
			html := env.client().get("/guide?embed=1" + tc.query).Text()
			assertContains(t, html, `data-color-mode="`+tc.mode+`"`)
			if tc.mode == "auto" {
				assertNotContains(t, html, "data-theme=")
			} else {
				assertContains(t, html, `data-theme="`+tc.mode+`"`)
			}
		})
	}
}
