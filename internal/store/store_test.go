package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/merlinz01/gnotus/internal/store/migrations"
	_ "modernc.org/sqlite"
)

func openTestDB(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gnotus.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db, path
}

func TestMigrateNewDatabase(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	for range 2 {
		if err := db.Migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	home, err := db.HomeDoc(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if home.URLPath != "/" || home.Title != "Home" || !home.Public {
		t.Fatalf("unexpected home page %+v", home)
	}
	if n, _ := db.CountDocs(ctx); n != 1 {
		t.Fatalf("%d documents, want 1", n)
	}
}

// pythonDatabase creates a database like the Python version of Gnotus
// left it, with its migration tool's table at the migration.
func pythonDatabase(t *testing.T, path, version string) {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	stmts := []string{
		migrations.BaselineSchema,
		`CREATE TABLE "aerich" ("id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
			"version" VARCHAR(255) NOT NULL, "app" VARCHAR(100) NOT NULL, "content" JSON NOT NULL)`,
		`INSERT INTO "aerich" ("version", "app", "content") VALUES ('6_20250612183301_None.py', 'gnotus', '{}')`,
		`INSERT INTO "aerich" ("version", "app", "content") VALUES ('` + version + `', 'gnotus', '{}')`,
		`INSERT INTO "users" ("created_at", "updated_at", "username", "password_hash", "role", "is_active")
			VALUES ('2025-06-13 18:04:08.323461+00:00', '2025-06-13 18:04:08.323461+00:00', 'admin', 'x', 2, 1)`,
		`INSERT INTO "docs" ("created_at", "updated_at", "title", "slug", "urlpath", "public", "markdown", "html", "subtitles")
			VALUES ('2026-01-15 17:41:14', '2026-01-15 17:41:14', 'Home', '', '/', 1, '', '', '[]')`,
		`INSERT INTO "docs" ("created_at", "updated_at", "title", "slug", "urlpath", "public", "markdown", "html",
			"parent_id", "subtitles", "summary")
			VALUES ('2025-06-14 22:50:45.397159+00:00', '2026-01-15 21:09:13+00:00', 'Guide', 'guide', '/guide', 1,
			'# Hi', '<h1>Hi</h1>', 1, '[{"title":"Hi","hash":"section-hi"}]', NULL)`,
	}
	for _, stmt := range stmts {
		if _, err := raw.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMigratePythonDatabase(t *testing.T) {
	db, path := openTestDB(t)
	pythonDatabase(t, path, "18_20261017202047_doc_subtitles.py")
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, _ := db.CountDocs(ctx); n != 2 {
		t.Fatalf("%d documents, want 2", n)
	}
	guide, err := db.DocByURLPath(ctx, "/guide")
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2025, 6, 14, 22, 50, 45, 397159000, time.UTC)
	if !guide.CreatedAt.Equal(want) || guide.Summary != nil || len(guide.Subtitles) != 1 ||
		guide.Subtitles[0].Hash != "section-hi" {
		t.Fatalf("unexpected document %+v", guide)
	}
	home, err := db.HomeDoc(ctx)
	if err != nil || !home.CreatedAt.Equal(time.Date(2026, 1, 15, 17, 41, 14, 0, time.UTC)) {
		t.Fatalf("unexpected home page %+v, %v", home, err)
	}
	user, err := db.UserByUsername(ctx, "admin")
	if err != nil || user.Role != RoleAdmin || !user.IsActive {
		t.Fatalf("unexpected user %+v, %v", user, err)
	}
}

func TestMigrateOldPythonDatabase(t *testing.T) {
	db, path := openTestDB(t)
	pythonDatabase(t, path, "17_20261017163005_doc_summary.py")
	err := db.Migrate(context.Background())
	if err == nil || !strings.Contains(err.Error(), "older Python version") {
		t.Fatalf("unexpected error %v", err)
	}
}

func TestUpdateDocURLPaths(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	home, _ := db.HomeDoc(ctx)
	create := func(parent *Doc, slug string) *Doc {
		d := &Doc{ParentID: &parent.ID, Title: slug, Slug: slug, URLPath: strings.TrimSuffix(parent.URLPath, "/") + "/" + slug}
		if err := db.CreateDoc(ctx, d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	a := create(home, "a")
	b := create(a, "b")
	c := create(b, "c")
	other := create(home, "other")

	if ok, _ := db.IsAncestor(ctx, a.ID, c.ID); !ok {
		t.Fatal("a should be an ancestor of c")
	}
	if ok, _ := db.IsAncestor(ctx, c.ID, a.ID); ok {
		t.Fatal("c isn't an ancestor of a")
	}
	if descendants, _ := db.Descendants(ctx, a.ID); len(descendants) != 2 {
		t.Fatalf("%d descendants, want 2", len(descendants))
	}

	// Move b under other and rename it
	b.ParentID = &other.ID
	b.Slug = "bee"
	if err := db.UpdateDoc(ctx, b, UpdateDocOptions{UpdateURLPaths: true}); err != nil {
		t.Fatal(err)
	}
	if b.URLPath != "/other/bee" {
		t.Fatalf("got %q", b.URLPath)
	}
	if c, _ = db.DocByID(ctx, c.ID); c.URLPath != "/other/bee/c" {
		t.Fatalf("got %q", c.URLPath)
	}

	// Deleting a document deletes its descendants
	if err := db.DeleteDoc(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DocByID(ctx, c.ID); err != ErrNotFound {
		t.Fatalf("descendant not deleted: %v", err)
	}
}

func TestTimestampsKeepMicroseconds(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 4, 5, 6, 7, 891234567, time.UTC)
	db.Now = func() time.Time { return now }
	u := &User{Username: "u", PasswordHash: "x", Role: RoleUser, IsActive: true}
	if err := db.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	var raw string
	db.QueryRow(`SELECT "created_at" || '' FROM "users" WHERE "id" = ?`, u.ID).Scan(&raw)
	if raw != "2026-03-04 05:06:07.891234+00:00" {
		t.Fatalf("stored %q", raw)
	}
	got, _ := db.UserByID(ctx, u.ID)
	if !got.CreatedAt.Equal(now.Truncate(time.Microsecond)) {
		t.Fatalf("got %v", got.CreatedAt)
	}
}

func TestOpenPathWithURICharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a#b?c%d.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database not created at %s: %v", path, err)
	}
}
