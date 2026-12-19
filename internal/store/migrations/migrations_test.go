package migrations

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	os.Exit(m.Run())
}

func openDB(t *testing.T) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gnotus.db")
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_txlock=immediate")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func hasTable(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

func upTo(version int) []Migration {
	for i, m := range All {
		if m.Version > version {
			return All[:i]
		}
	}
	return All
}

func appliedNames(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.Query(`SELECT "name" FROM "gnotus_migrations" ORDER BY "version"`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestNewDatabase(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	for range 2 {
		if err := Run(ctx, db, ""); err != nil {
			t.Fatal(err)
		}
	}
	if names := appliedNames(t, db); len(names) != len(All) {
		t.Fatalf("applied %v", names)
	}
	var title, urlpath, slug string
	var public bool
	if err := db.QueryRow(`SELECT "title", "urlpath", "slug", "public" FROM "docs" WHERE "parent_id" IS NULL`).
		Scan(&title, &urlpath, &slug, &public); err != nil {
		t.Fatal(err)
	}
	if title != "Home" || urlpath != "/" || slug != "" || !public {
		t.Fatalf("home page %q %q %q %v", title, urlpath, slug, public)
	}
	if hasTable(t, db, "aerich") {
		t.Fatal("aerich table created")
	}
}

// pythonDatabase makes the database like one the Python version migrated
// up to the version, recording its migrations in the aerich table.
func pythonDatabase(t *testing.T, db *sql.DB, version int) {
	t.Helper()
	if err := run(context.Background(), db, upTo(version), ""); err != nil {
		t.Fatal(err)
	}
	exec(t, db, `DROP TABLE "gnotus_migrations"`)
	exec(t, db, `CREATE TABLE "aerich" ("id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
		"version" VARCHAR(255) NOT NULL, "app" VARCHAR(100) NOT NULL, "content" JSON NOT NULL)`)
	for _, m := range upTo(version) {
		exec(t, db, `INSERT INTO "aerich" ("version", "app", "content") VALUES (?, 'gnotus', '{}')`, m.Aerich)
	}
}

// A database the Python version migrated partway is brought up to date by
// applying only the migrations not in the aerich table.
func TestOldPythonDatabase(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	pythonDatabase(t, db, 10)
	exec(t, db, `INSERT INTO "docs" ("title", "urlpath", "public", "metadata", "markdown", "html")
		VALUES ('A', 'a', 1, '{"subtitles": [{"title": "Hi", "hash": "section-hi"}]}', '', '')`)
	exec(t, db, `INSERT INTO "docs" ("title", "urlpath", "public", "metadata", "markdown", "html", "parent_id")
		VALUES ('B', 'a/b', 0, '{}', '', '', 1)`)
	if err := Run(ctx, db, ""); err != nil {
		t.Fatal(err)
	}
	if names := appliedNames(t, db); len(names) != len(All) {
		t.Fatalf("applied %v", names)
	}
	rows, err := db.Query(`SELECT d."urlpath", d."slug", d."subtitles", p."urlpath"
		FROM "docs" d LEFT JOIN "docs" p ON p."id" = d."parent_id" ORDER BY d."id"`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got [][4]string
	for rows.Next() {
		var r [4]string
		var parent sql.NullString
		if err := rows.Scan(&r[0], &r[1], &r[2], &parent); err != nil {
			t.Fatal(err)
		}
		r[3] = parent.String
		got = append(got, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := [][4]string{
		{"/a", "a", `[{"title":"Hi","hash":"section-hi"}]`, "/"},
		{"/a/b", "b", "[]", "/a"},
		{"/", "", "[]", ""},
	}
	if len(got) != len(want) {
		t.Fatalf("docs %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("doc %d: got %q, want %q", i, got[i], want[i])
		}
	}
}

// A database the Python version fully migrated isn't changed.
func TestCurrentPythonDatabase(t *testing.T) {
	db := openDB(t)
	pythonDatabase(t, db, 18)
	// Applying the migrations again would fail
	if err := Run(context.Background(), db, ""); err != nil {
		t.Fatal(err)
	}
	if names := appliedNames(t, db); len(names) != len(All) {
		t.Fatalf("applied %v", names)
	}
	var docs int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "docs"`).Scan(&docs); err != nil {
		t.Fatal(err)
	}
	if docs != 1 || hasTable(t, db, "aerich") {
		t.Fatalf("%d docs, aerich table kept: %v", docs, hasTable(t, db, "aerich"))
	}
}

// An existing database is copied before it's migrated, as it was.
func TestBackup(t *testing.T) {
	db := openDB(t)
	ctx := context.Background()
	pythonDatabase(t, db, 10)
	dir := t.TempDir()
	backupPath := filepath.Join(dir, "backup.db")
	if err := Run(ctx, db, backupPath); err != nil {
		t.Fatal(err)
	}
	backup, err := sql.Open("sqlite", "file:"+backupPath)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var slugColumns int
	if err := backup.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('docs') WHERE name = 'slug'`).
		Scan(&slugColumns); err != nil {
		t.Fatal(err)
	}
	if !hasTable(t, backup, "aerich") || hasTable(t, backup, "gnotus_migrations") || slugColumns != 0 {
		t.Fatal("the backup isn't the database before migrating")
	}

	// Nothing is copied when there's nothing to migrate
	if err := Run(ctx, db, filepath.Join(dir, "unchanged.db")); err != nil {
		t.Fatal(err)
	}
	// or for a new database
	if err := Run(ctx, openDB(t), filepath.Join(dir, "new.db")); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("unexpected backups %v", entries)
	}
}
