package search

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

// fakeMeilisearch records requests and responds with canned responses by "METHOD path".
type fakeMeilisearch struct {
	mu        sync.Mutex
	requests  []string
	bodies    map[string]string
	responses map[string]string
	statuses  map[string]int
}

func newFake(t *testing.T) (*fakeMeilisearch, *Client) {
	f := &fakeMeilisearch{bodies: map[string]string{}, responses: map[string]string{}, statuses: map[string]int{}}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		key := r.Method + " " + r.URL.RequestURI()
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, key)
		f.bodies[key] = string(body)
		resp, ok := f.responses[key]
		status := f.statuses[key]
		f.mu.Unlock()
		if !ok {
			resp = `{"taskUid": 1}`
		}
		if status == 0 {
			status = http.StatusAccepted
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write([]byte(resp))
	}))
	t.Cleanup(ts.Close)
	return f, New(ts.URL+"/", "key", "docs")
}

func TestIndexing(t *testing.T) {
	f, c := newFake(t)
	ctx := context.Background()
	if err := c.CreateOrUpdateIndex(ctx); err != nil {
		t.Fatal(err)
	}
	doc := &store.Doc{ID: 5, Title: "Guide", URLPath: "/guide", HTML: "<h1>Guide</h1><p>A &amp; B</p>", Public: true}
	if err := c.IndexDocs(ctx, doc); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteDoc(ctx, 5); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"POST /indexes", "PATCH /indexes/docs/settings",
		"PUT /indexes/docs/documents?primaryKey=id", "DELETE /indexes/docs/documents/5",
	}
	if strings.Join(f.requests, "\n") != strings.Join(want, "\n") {
		t.Fatalf("requests:\n%s", strings.Join(f.requests, "\n"))
	}
	var docs []Doc
	if err := json.Unmarshal([]byte(f.bodies["PUT /indexes/docs/documents?primaryKey=id"]), &docs); err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 || docs[0] != (Doc{ID: "5", URLPath: "/guide", Title: "Guide", Text: "Guide\nA & B", Public: true}) {
		t.Fatalf("indexed %+v", docs)
	}
	var settings map[string]any
	if err := json.Unmarshal([]byte(f.bodies["PATCH /indexes/docs/settings"]), &settings); err != nil {
		t.Fatal(err)
	}
	if settings["filterableAttributes"].([]any)[0] != "public" {
		t.Fatalf("settings %v", settings)
	}
}

func TestReplaceAllWaitsForTask(t *testing.T) {
	f, c := newFake(t)
	f.responses["POST /indexes/docs/documents?primaryKey=id"] = `{"taskUid": 7}`
	f.statuses["GET /tasks/7"] = http.StatusOK
	f.responses["GET /tasks/7"] = `{"uid": 7, "status": "failed", "error": {"message": "bad document"}}`
	err := c.ReplaceAll(context.Background(), []*store.Doc{{ID: 1}})
	if err == nil || !strings.Contains(err.Error(), "bad document") {
		t.Fatalf("unexpected error %v", err)
	}
	f.responses["GET /tasks/7"] = `{"uid": 7, "status": "succeeded"}`
	if err := c.ReplaceAll(context.Background(), []*store.Doc{{ID: 1}}); err != nil {
		t.Fatal(err)
	}
}

func TestSearch(t *testing.T) {
	f, c := newFake(t)
	f.statuses["POST /indexes/docs/search"] = http.StatusOK
	f.responses["POST /indexes/docs/search"] = `{"hits": [{"id": "3", "urlpath": "/a", "public": false,
		"_formatted": {"title": "Install <guide>", "text": "how to install & run"}},
		{"id": "4", "urlpath": "/b", "public": true, "_formatted": {"title": "Broken highlight", "text": ""}}]}`
	results, err := c.Search(context.Background(), "install", true)
	if err != nil {
		t.Fatal(err)
	}
	want := []Result{
		{ID: 3, URLPath: "/a", Title: `<em class="search-highlight">Install</em> &lt;guide&gt;`,
			Text: `how to <em class="search-highlight">install</em> &amp; run`},
		{ID: 4, URLPath: "/b", Public: true, Title: "Broken highlight"},
	}
	if len(results) != 2 || results[0] != want[0] || results[1] != want[1] {
		t.Fatalf("results %+v", results)
	}
	var params map[string]any
	if err := json.Unmarshal([]byte(f.bodies["POST /indexes/docs/search"]), &params); err != nil {
		t.Fatal(err)
	}
	if params["q"] != "install" || params["filter"].([]any)[0] != "public = true" {
		t.Fatalf("params %v", params)
	}
}

func TestStatus(t *testing.T) {
	f, c := newFake(t)
	f.statuses["GET /indexes/docs"] = http.StatusNotFound
	f.responses["GET /indexes/docs"] = `{"message": "Index not found", "code": "index_not_found"}`
	if s := c.Status(context.Background()); s.Exists || s.Error != "" {
		t.Fatalf("status %+v", s)
	}
	f.statuses["GET /indexes/docs"] = http.StatusOK
	f.responses["GET /indexes/docs"] = `{"uid": "docs", "updatedAt": "2026-01-02T03:04:05.123Z"}`
	f.statuses["GET /indexes/docs/stats"] = http.StatusOK
	f.responses["GET /indexes/docs/stats"] = `{"numberOfDocuments": 12, "isIndexing": true}`
	f.statuses["GET /indexes/docs/settings/filterable-attributes"] = http.StatusOK
	f.responses["GET /indexes/docs/settings/filterable-attributes"] = `["public"]`
	s := c.Status(context.Background())
	if !s.Exists || !s.Configured || s.DocumentCount != 12 || !s.IsIndexing || s.UpdatedAt == nil {
		t.Fatalf("status %+v", s)
	}
	f.responses["GET /indexes/docs/settings/filterable-attributes"] = `[]`
	if s := c.Status(context.Background()); s.Configured {
		t.Fatalf("status %+v", s)
	}
	c.URL = "http://127.0.0.1:1"
	if s := c.Status(context.Background()); s.Error == "" {
		t.Fatalf("status %+v", s)
	}
}
