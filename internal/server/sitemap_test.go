package server

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

func TestRobotsTxt(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	resp := c.get("/robots.txt").expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	want := "User-agent: *\n" +
		"Allow: /\n" +
		"Disallow: /api/\n" +
		"Allow: /api/icon\n" +
		"Allow: /api/uploads/\n" +
		"Disallow: /_partial/\n" +
		"\nSitemap: " + env.settings.BaseURL + "/sitemap.xml\n"
	if resp.Text() != want {
		t.Fatalf("robots.txt is %q, want %q", resp.Text(), want)
	}
	resp = c.do(http.MethodHead, "/robots.txt", nil).expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "text/plain; charset=utf-8" {
		t.Fatalf("HEAD content type %q", ct)
	}
}

// sitemapLastmod formats a time like Python's isoformat(timespec="seconds").
func sitemapLastmod(d *store.Doc) string {
	return d.UpdatedAt.UTC().Format("2006-01-02T15:04:05") + "+00:00"
}

func TestSitemap(t *testing.T) {
	env := newTestEnv(t)
	doc1 := env.insertDoc(&store.Doc{Title: "Test Document", Slug: "test-document",
		URLPath: "/test-document", Public: true})
	doc2 := env.insertDoc(&store.Doc{Title: "Another Document", Slug: "another-document",
		URLPath: "/another-document", Public: true})
	c := env.client()
	resp := c.get("/sitemap.xml").expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "application/xml; charset=utf-8" {
		t.Fatalf("content type %q", ct)
	}
	base := env.settings.BaseURL
	want := "<?xml version='1.0' encoding='utf-8'?>\n" +
		`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">` +
		"<url>" +
		"<loc>" + base + "/another-document</loc>" +
		"<lastmod>" + sitemapLastmod(doc2) + "</lastmod>" +
		"</url>" +
		"<url>" +
		"<loc>" + base + "/test-document</loc>" +
		"<lastmod>" + sitemapLastmod(doc1) + "</lastmod>" +
		"</url>" +
		"</urlset>"
	if resp.Text() != want {
		t.Fatalf("sitemap is\n%s\nwant\n%s", resp.Text(), want)
	}
	resp = c.do(http.MethodHead, "/sitemap.xml", nil).expectStatus(http.StatusOK)
	if ct := resp.Header.Get("Content-Type"); ct != "application/xml; charset=utf-8" {
		t.Fatalf("HEAD content type %q", ct)
	}
}

func TestFavicon(t *testing.T) {
	env := newTestEnv(t)
	c := env.client()
	resp := c.get("/favicon.ico").expectStatus(http.StatusOK)
	if !bytes.Equal(resp.Body, c.get("/api/icon").Body) {
		t.Fatal("favicon differs from /api/icon")
	}
}
