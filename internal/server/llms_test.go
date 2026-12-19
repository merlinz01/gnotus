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
