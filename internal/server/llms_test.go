package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

func TestLLMsTxt(t *testing.T) {
	env := newTestEnv(t)
	homeSummary := "A knowledge base\nabout things."
	home := env.insertDoc(&store.Doc{Title: "Home", Public: true, Summary: &homeSummary})
	guideSummary := "How to [use] it."
	guide := env.insertDoc(&store.Doc{Title: "Guide [v2]", Slug: "guide", ParentID: &home.ID, Public: true,
		Summary: &guideSummary, Markdown: "Guide text"})
	env.insertDoc(&store.Doc{Title: "Install", Slug: "install", ParentID: &guide.ID, Public: true,
		Markdown: "Install text"})
	secret := env.insertDoc(&store.Doc{Title: "Secret", Slug: "secret", ParentID: &home.ID,
		Markdown: "Secret text"})
	env.insertDoc(&store.Doc{Title: "Hidden", Slug: "hidden", ParentID: &secret.ID, Public: true,
		Markdown: "Hidden text"})
	anon := env.client()

	// Off by default
	anon.get("/llms.txt").expectStatus(http.StatusNotFound)
	anon.get("/llms-full.txt").expectStatus(http.StatusNotFound)

	// Only admins can turn it on
	env.client().loginAs(env.user()).put("/api/config", map[string]any{"llms_txt": true}).
		expectStatus(http.StatusForbidden)
	admin := env.client().loginAs(env.admin())
	data := admin.put("/api/config", map[string]any{"llms_txt": true}).expectStatus(http.StatusOK).Object()
	if data["llms_txt"] != true {
		t.Fatalf("llms_txt %v", data["llms_txt"])
	}
	assertContains(t, admin.get("/_settings").Text(), `name="llms_txt" class="toggle toggle-primary" checked>`)

	base := env.settings.BaseURL
	resp := anon.get("/llms.txt").expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Errorf("Content-Type %q", ct)
	}
	want := "# Gnotus\n\n> A knowledge base about things.\n\n## Documents\n\n" +
		"- [Home](" + base + "/.md)\n" +
		"- [Guide \\[v2\\]](" + base + "/guide.md): How to [use] it.\n" +
		"  - [Install](" + base + "/guide/install.md)\n" +
		"\n## Optional\n\n- [Full text](" + base + "/llms-full.txt): All of the documents above in one file\n"
	if got := resp.Text(); got != want {
		t.Errorf("llms.txt:\n%s\nwant:\n%s", got, want)
	}

	full := anon.get("/llms-full.txt").expectStatus(http.StatusOK).Text()
	assertContains(t, full, "Guide text")
	assertContains(t, full, "Install text")
	for _, private := range []string{"Secret", "Hidden"} {
		if strings.Contains(full, private) {
			t.Errorf("llms-full.txt has %q", private)
		}
	}

	// Turning it off hides them again
	admin.put("/api/config", map[string]any{"llms_txt": false}).expectStatus(http.StatusOK)
	anon.get("/llms.txt").expectStatus(http.StatusNotFound)
	anon.get("/llms-full.txt").expectStatus(http.StatusNotFound)
}

// enableLLMsTxt turns on llms.txt.
func (e *testEnv) enableLLMsTxt() {
	e.t.Helper()
	if err := e.db.SetSetting(e.t.Context(), "llms_txt", true); err != nil {
		e.t.Fatal(err)
	}
	e.srv.InvalidateCaches()
}

func TestLLMsTxtSetting(t *testing.T) {
	env := newTestEnv(t)
	env.createHome()
	admin := env.client().loginAs(env.admin())
	assertContains(t, admin.get("/_settings").Text(), `name="llms_txt" class="toggle toggle-primary">`)

	// Only booleans
	for _, value := range []any{"yes", 1} {
		admin.put("/api/config", map[string]any{"llms_txt": value}).expectStatus(http.StatusUnprocessableEntity)
	}

	// Saving other settings leaves it as it is
	admin.put("/api/config", map[string]any{"llms_txt": true}).expectStatus(http.StatusOK)
	data := admin.put("/api/config", map[string]any{"site_name": "Docs"}).expectStatus(http.StatusOK).Object()
	if data["llms_txt"] != true {
		t.Errorf("llms_txt %v after saving the site name", data["llms_txt"])
	}
	env.client().get("/llms.txt").expectStatus(http.StatusOK)
}

func TestLLMsTxtOnlyPublic(t *testing.T) {
	env := newTestEnv(t)
	home := env.createHome()
	env.insertDoc(&store.Doc{Title: "Secret", Slug: "secret", ParentID: &home.ID, Markdown: "Secret text"})
	env.enableLLMsTxt()

	// Even for users who can see private documents
	admin := env.client().loginAs(env.admin())
	for _, path := range []string{"/llms.txt", "/llms-full.txt"} {
		if text := admin.get(path).expectStatus(http.StatusOK).Text(); strings.Contains(text, "Secret") {
			t.Errorf("%s has a private document for an admin", path)
		}
	}
}

func TestLLMsTxtPrivateHome(t *testing.T) {
	env := newTestEnv(t)
	home := env.insertDoc(&store.Doc{Title: "Home", Markdown: "Home text"})
	env.insertDoc(&store.Doc{Title: "Guide", Slug: "guide", ParentID: &home.ID, Public: true, Markdown: "Guide text"})
	env.enableLLMsTxt()

	// Nothing public can be reached, so there's only the site name
	if text := env.client().get("/llms.txt").expectStatus(http.StatusOK).Text(); text != "# Gnotus\n" {
		t.Errorf("llms.txt %q", text)
	}
	full := env.client().get("/llms-full.txt").expectStatus(http.StatusOK).Text()
	if strings.Contains(full, "Home text") || strings.Contains(full, "Guide text") {
		t.Errorf("llms-full.txt %q", full)
	}
}

func TestLLMsTxtNoHome(t *testing.T) {
	env := newTestEnv(t)
	env.enableLLMsTxt()
	if text := env.client().get("/llms.txt").expectStatus(http.StatusOK).Text(); text != "# Gnotus\n" {
		t.Errorf("llms.txt %q", text)
	}
	env.client().get("/llms-full.txt").expectStatus(http.StatusOK)
}

func TestLLMsTxtComputedSummary(t *testing.T) {
	env := newTestEnv(t)
	home := env.insertDoc(&store.Doc{Title: "Home", Public: true, HTML: "<p>Welcome\nto the docs.</p>"})
	env.enableLLMsTxt()
	assertContains(t, env.client().get("/llms.txt").Text(), "\n> Welcome to the docs.\n")
	// And saves it, like the pages do
	if summary := env.reloadDoc(home.ID).Summary; summary == nil || *summary != "Welcome to the docs." {
		t.Errorf("summary %v", summary)
	}
}

func TestLLMsTxtCaching(t *testing.T) {
	env := newTestEnv(t)
	env.createHome()
	env.enableLLMsTxt()
	for _, path := range []string{"/llms.txt", "/llms-full.txt"} {
		resp := env.client().get(path).expectStatus(http.StatusOK)
		etag := resp.Header.Get("ETag")
		if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" || etag == "" {
			t.Errorf("%s Cache-Control %q, ETag %q", path, cc, etag)
		}
		env.client().get(path, withHeader("If-None-Match", etag)).expectStatus(http.StatusNotModified)
	}
}
