package search

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/merlinz01/gnotus/internal/store"
)

func newTestIndex(t *testing.T) (*store.DB, *Index) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return db, New(db.DB)
}

func addDoc(t *testing.T, db *store.DB, parent *store.Doc, title, slug, html string, public bool) *store.Doc {
	t.Helper()
	ctx := context.Background()
	if parent == nil {
		home, err := db.HomeDoc(ctx)
		if err != nil {
			t.Fatal(err)
		}
		parent = home
	}
	d := &store.Doc{ParentID: &parent.ID, Title: title, Slug: slug, URLPath: parent.URLPath + "/" + slug,
		HTML: html, Public: public, Subtitles: []store.Subtitle{}}
	if parent.URLPath == "/" {
		d.URLPath = "/" + slug
	}
	if err := db.CreateDoc(ctx, d); err != nil {
		t.Fatal(err)
	}
	return d
}

func search(t *testing.T, x *Index, query string, publicOnly bool) []Result {
	t.Helper()
	results, err := x.Search(context.Background(), query, publicOnly)
	if err != nil {
		t.Fatal(err)
	}
	return results
}

func titles(results []Result) string {
	var titles []string
	for _, r := range results {
		titles = append(titles, r.Title)
	}
	return strings.Join(titles, " | ")
}

const em = `<em class="search-highlight">`

func TestSearch(t *testing.T) {
	db, x := newTestIndex(t)
	guide := addDoc(t, db, nil, "Installing Gnotus", "install",
		"<h1>Setup</h1><p>Run docker compose to set up the <b>configuration</b> &amp; data.</p>", true)
	addDoc(t, db, nil, "Private notes", "jottings", "<p>How we install the secrets.</p>", false)

	results := search(t, x, "install", true)
	if len(results) != 1 {
		t.Fatalf("public results: %+v", results)
	}
	want := Result{ID: guide.ID, URLPath: "/install", Public: true,
		Title: em + "Installing</em> Gnotus",
		Text:  "Setup\nRun docker compose to set up the\nconfiguration\n&amp; data."}
	if results[0] != want {
		t.Fatalf("got %+v\nwant %+v", results[0], want)
	}

	// The title counts more than the text
	if got := titles(search(t, x, "install", false)); got != em+"Installing</em> Gnotus | Private notes" {
		t.Fatalf("results %s", got)
	}
	// Words match the start of longer words, and all words must match
	if got := search(t, x, "docker conf", false); len(got) != 1 ||
		!strings.Contains(got[0].Text, em+"docker</em> compose") || !strings.Contains(got[0].Text, em+"configuration</em>") {
		t.Fatalf("results %+v", got)
	}
	if got := search(t, x, "docker secrets", false); len(got) != 0 {
		t.Fatalf("results %+v", got)
	}
	// Short words match only whole words, and stop words are left out
	if got := search(t, x, "ru the", false); len(got) != 0 {
		t.Fatalf("results %+v", got)
	}
	if got := search(t, x, "the and", false); len(got) != 0 {
		t.Fatalf("results %+v", got)
	}
	// The slug, the last part of the URL path, is searched too
	if got := titles(search(t, x, "jottings", false)); got != "Private notes" {
		t.Fatalf("results %s", got)
	}
}

func TestSearchQuerySyntax(t *testing.T) {
	db, x := newTestIndex(t)
	addDoc(t, db, nil, "Quotes", "quotes", "<p>Say NOT AND OR near</p>", true)
	for _, q := range []string{`"say`, `say*`, `NOT say`, `say OR`, `near(say)`, `say:`, `{say}`, `-say ^`} {
		if got := search(t, x, q, false); len(got) != 1 {
			t.Fatalf("searching for %q: %+v", q, got)
		}
	}
}

func TestSearchIgnoresWordsBeyondLimit(t *testing.T) {
	db, x := newTestIndex(t)
	addDoc(t, db, nil, "Words", "words", "<p>one two three four five six seven eight nine ten</p>", true)
	query := "one two three four five six seven eight nine ten missing"
	if got := search(t, x, query, false); len(got) != 1 {
		t.Fatalf("searching for %q: %+v", query, got)
	}
}

func TestSearchTypos(t *testing.T) {
	db, x := newTestIndex(t)
	addDoc(t, db, nil, "Configuration", "config", "<p>Set the environment variables.</p>", true)
	for q, want := range map[string]bool{
		"configuraton":     true,  // A missing letter
		"cnofiguration":    true,  // Swapped letters
		"cnofiguratoin":    true,  // Two typos in a long word
		"enviornment vari": true,  // A typo, and a prefix
		"varaibles":        true,  // One typo in a 9-letter word
		"vraaibles":        false, // Two typos in a 9-letter word
		"teh":              false, // Short words aren't corrected
		"configurations":   true,
	} {
		got := search(t, x, q, false)
		if (len(got) == 1) != want {
			t.Errorf("searching for %q: %+v", q, got)
		}
		if want && len(got) == 1 && !strings.Contains(got[0].Title+got[0].Text, em) {
			t.Errorf("searching for %q didn't highlight: %+v", q, got)
		}
	}
}

func TestSearchHighlightsTyposInExactMatches(t *testing.T) {
	db, x := newTestIndex(t)
	addDoc(t, db, nil, "Private $tuff!", "private-stuff", "<p>Some stuf here.</p>", true)
	// The slug matches exactly, and the title and text have typos of the word
	got := search(t, x, "stuff", false)
	if len(got) != 1 || got[0].Title != "Private $"+em+"tuff</em>!" || got[0].Text != "Some "+em+"stuf</em> here." {
		t.Fatalf("results %+v", got)
	}
}

func TestSearchPrefersExactMatches(t *testing.T) {
	db, x := newTestIndex(t)
	addDoc(t, db, nil, "Instill", "instill", "", true)
	var last *store.Doc
	for i := range maxResults {
		last = addDoc(t, db, nil, fmt.Sprintf("Install %d", i), fmt.Sprintf("install-%d", i), "", true)
	}
	// "instill" is a typo of "install", but there are enough exact results
	if got := search(t, x, "install", false); len(got) != maxResults || strings.Contains(titles(got), "Instill") {
		t.Fatalf("results %s", titles(got))
	}
	if err := db.DeleteDoc(context.Background(), last.ID); err != nil {
		t.Fatal(err)
	}
	if got := search(t, x, "install", false); len(got) != maxResults || got[maxResults-1].Title != em+"Instill</em>" {
		t.Fatalf("results %s", titles(got))
	}
}

func TestIndexFollowsChanges(t *testing.T) {
	db, x := newTestIndex(t)
	ctx := context.Background()
	parent := addDoc(t, db, nil, "Guides", "guides", "<p>All the guides.</p>", true)
	child := addDoc(t, db, parent, "Backups", "backups", "<p>Copy the data folder.</p>", true)

	child.Title = "Restoring"
	child.HTML = "<p>Copy the folder back.</p>"
	if err := db.SaveDoc(ctx, child); err != nil {
		t.Fatal(err)
	}
	if got := search(t, x, "backups", false); len(got) != 1 || got[0].URLPath != "/guides/backups" {
		t.Fatalf("results %+v", got)
	}
	if got := titles(search(t, x, "restoring back", false)); got != em+"Restoring</em>" {
		t.Fatalf("results %s", got)
	}

	// Only the last part of the URL path is searched, so renaming the parent
	// changes the child's URL path but not what it matches
	parent.Slug = "manuals"
	if err := db.UpdateDoc(ctx, parent, store.UpdateDocOptions{UpdateURLPaths: true}); err != nil {
		t.Fatal(err)
	}
	if got := titles(search(t, x, "manuals", false)); got != "Guides" {
		t.Fatalf("results %s", got)
	}
	if got := search(t, x, "restoring", false); len(got) != 1 || got[0].URLPath != "/manuals/backups" {
		t.Fatalf("results %+v", got)
	}

	// Visibility is checked when searching
	child.Public = false
	if err := db.SaveDoc(ctx, child); err != nil {
		t.Fatal(err)
	}
	if got := search(t, x, "restoring", true); len(got) != 0 {
		t.Fatalf("results %+v", got)
	}

	// Deleting the parent deletes the child
	if err := db.DeleteDoc(ctx, parent.ID); err != nil {
		t.Fatal(err)
	}
	if got := search(t, x, "restoring", false); len(got) != 0 {
		t.Fatalf("results %+v", got)
	}
	if s := x.Status(ctx); !s.InSync || s.DocumentCount != 1 || s.Error != "" {
		t.Fatalf("status %+v", s)
	}
}

func TestStatusAndRebuild(t *testing.T) {
	db, x := newTestIndex(t)
	ctx := context.Background()
	addDoc(t, db, nil, "Guide", "guide", "<p>Text</p>", true)
	if s := x.Status(ctx); !s.InSync || s.DocumentCount != 2 || s.Error != "" {
		t.Fatalf("status %+v", s)
	}
	// Changes made without the triggers leave the index out of date
	for _, q := range []string{
		`DROP TRIGGER "docs_search_update"`,
		`UPDATE "docs" SET "title" = 'Manual' WHERE "slug" = 'guide'`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if s := x.Status(ctx); s.InSync || s.Error != "" {
		t.Fatalf("status %+v", s)
	}
	n, err := x.Rebuild(ctx)
	if err != nil || n != 2 {
		t.Fatalf("rebuilt %d: %v", n, err)
	}
	if s := x.Status(ctx); !s.InSync {
		t.Fatalf("status %+v", s)
	}
	if got := titles(search(t, x, "manual", false)); got != em+"Manual</em>" {
		t.Fatalf("results %s", got)
	}
	db.Close()
	if s := x.Status(ctx); s.Error == "" {
		t.Fatalf("status %+v", s)
	}
}

func TestEditDistance(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want int
	}{
		{"kitten", "sitting", 3},
		{"abc", "abc", 0},
		{"abcd", "abdc", 1},
		{"", "abc", 3},
		{"café", "cafe", 1},
		{"configuration", "cnofiguratoin", 2},
	} {
		if got := editDistance(tc.a, tc.b, 5); got != tc.want {
			t.Errorf("editDistance(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
	if got := editDistance("kitten", "sitting", 1); got != 2 {
		t.Errorf("limited distance is %d", got)
	}
}
