package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/config"
	"github.com/merlinz01/gnotus/internal/store"
)

func TestCreateSampleData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	settings := config.Defaults()
	settings.DBURL = "sqlite:" + filepath.Join(dir, "sample.db")
	settings.UploadsDir = filepath.Join(dir, "uploads")
	settings.SessionCookie = testSessionCookie
	settings.SessionHTTPSOnly = false
	settings.LogLevel = "ERROR"
	if err := settings.Validate(); err != nil {
		t.Fatal(err)
	}
	path, _ := settings.SQLitePath()
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	data, err := CreateSampleData(ctx, settings, db, "password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSampleData(ctx, settings, db, "password"); err == nil {
		t.Fatal("filled a database that already had users")
	}
	srv, err := New(settings, db)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	env := &testEnv{t: t, srv: srv, db: db, settings: settings, ts: ts}
	admin, err := db.UserByUsername(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	c := env.client().loginAs(admin)
	anon := env.client()

	if len(data.Users) != len(sampleUsers) {
		t.Errorf("got %d users", len(data.Users))
	}
	paths := map[string]bool{}
	for _, d := range sampleDocs {
		paths["/"+d.path] = true
	}
	link := regexp.MustCompile(`\]\((/[^)]*)\)`)
	for _, sd := range sampleDocs {
		doc, err := db.DocByURLPath(ctx, "/"+sd.path)
		if err != nil {
			t.Fatalf("%s: %v", sd.path, err)
		}
		if n, _ := db.CountRevisions(ctx, doc.ID); n != len(sd.authors) {
			t.Errorf("%s has %d revisions, want %d", sd.path, n, len(sd.authors))
		}
		if strings.Contains(doc.Markdown, "{{") {
			t.Errorf("%s has a placeholder left", sd.path)
		}
		for _, m := range link.FindAllStringSubmatch(doc.Markdown, -1) {
			target, hash, _ := strings.Cut(m[1], "#")
			if strings.HasPrefix(target, "/api/") {
				continue
			}
			if !paths[target] {
				t.Errorf("%s links to missing page %s", sd.path, m[1])
			} else if linked, _ := db.DocByURLPath(ctx, target); hash != "" &&
				!strings.Contains(linked.HTML, `id="`+hash+`"`) {
				t.Errorf("%s links to missing heading %s", sd.path, m[1])
			}
		}
		c.get(doc.URLPath).expectStatus(http.StatusOK)
		if status := anon.get(doc.URLPath).StatusCode; (status == http.StatusOK) != sd.public {
			t.Errorf("%s: anonymous status %d, public %v", sd.path, status, sd.public)
		}
	}

	uploads, err := db.ListUploads(ctx, 0, 10)
	if err != nil || len(uploads) != len(sampleUploads) {
		t.Fatalf("uploads %v, %v", uploads, err)
	}
	for _, u := range uploads {
		resp := c.get("/api/uploads/" + strconv.FormatInt(u.ID, 10) + "/download").expectStatus(http.StatusOK)
		if len(resp.Body) != int(u.Size) {
			t.Errorf("%s: got %d bytes, want %d", u.Filename, len(resp.Body), u.Size)
		}
	}

	if home := anon.get("/").Text(); !strings.Contains(home, sampleSiteName) || !strings.Contains(home, "fictional sample data") {
		t.Error("the home page doesn't say the sample is fictional")
	}
	shared := anon.get(strings.TrimPrefix(data.ShareLinkURL, settings.BaseURL)).expectStatus(http.StatusOK)
	if !strings.Contains(shared.Text(), "Release planning meeting") {
		t.Error("the share link doesn't show the shared page")
	}
	results := anon.post("/api/docs/search", map[string]any{"query": "frost"}).
		expectStatus(http.StatusOK).Text()
	if !strings.Contains(results, `"urlpath":"/release-notes/3-2"`) {
		t.Errorf("search results %s", results)
	}
}
