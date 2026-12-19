package store

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

// Timestamps written by the Python version, or by SQLite's
// CURRENT_TIMESTAMP, are read too.
func TestReadPythonTimestamps(t *testing.T) {
	db, _ := openTestDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	stmts := []string{
		`UPDATE "docs" SET "created_at" = '2026-01-15 17:41:14' WHERE "parent_id" IS NULL`,
		`INSERT INTO "users" ("created_at", "updated_at", "username", "password_hash", "role", "is_active")
			VALUES ('2025-06-13 18:04:08.323461+00:00', '2025-06-13 18:04:08.323461+00:00', 'admin', 'x', 2, 1)`,
		`INSERT INTO "docs" ("created_at", "updated_at", "title", "slug", "urlpath", "public", "markdown", "html",
			"parent_id", "subtitles", "summary")
			SELECT '2025-06-14 22:50:45.397159+00:00', '2026-01-15 21:09:13+00:00', 'Guide', 'guide', '/guide', 1,
			'# Hi', '<h1>Hi</h1>', "id", '[{"title":"Hi","hash":"section-hi"}]', NULL
			FROM "docs" WHERE "parent_id" IS NULL`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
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
	if err := db.QueryRow(`SELECT "created_at" || '' FROM "users" WHERE "id" = ?`, u.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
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

func TestMigrateBacksUpNextToDatabase(t *testing.T) {
	db, path := openTestDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM "gnotus_migrations" WHERE "version" = 19`); err != nil {
		t.Fatal(err)
	}
	db.Now = func() time.Time { return time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC) }
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".backup-20260102-150405"); err != nil {
		t.Fatal(err)
	}
}

func TestBackup(t *testing.T) {
	db, path := openTestDB(t)
	ctx := context.Background()
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	db.Now = func() time.Time { return time.Date(2026, 1, 2, 15, 4, 5, 0, time.UTC) }
	backupPath, err := db.Backup(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if backupPath != path+".backup-20260102-150405" {
		t.Fatalf("backup path is %q", backupPath)
	}
	backup, err := Open(backupPath)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if n, err := backup.CountDocs(ctx); err != nil || n != 1 {
		t.Fatalf("backup has %d documents, %v", n, err)
	}
	// An existing file isn't overwritten
	if _, err := db.Backup(ctx, backupPath); err == nil {
		t.Fatal("backed up over an existing file")
	}
	other := filepath.Join(t.TempDir(), "copy.db")
	if got, err := db.Backup(ctx, other); err != nil || got != other {
		t.Fatalf("backup to %q: %q, %v", other, got, err)
	}
}
