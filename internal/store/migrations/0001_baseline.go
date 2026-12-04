package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// BaselineSchema is the schema as the Python version of Gnotus left it.
const BaselineSchema = `
CREATE TABLE IF NOT EXISTS "users" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "username" VARCHAR(50) NOT NULL UNIQUE,
    "password_hash" VARCHAR(1024) NOT NULL,
    "role" SMALLINT NOT NULL DEFAULT 1 /* USER: 1, ADMIN: 2, VIEWER: 3 */,
    "is_active" INT NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS "docs" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "title" VARCHAR(255) NOT NULL,
    "urlpath" VARCHAR(255) NOT NULL UNIQUE,
    "public" INT NOT NULL DEFAULT 0,
    "markdown" TEXT NOT NULL,
    "html" TEXT NOT NULL,
    "order" INT NOT NULL DEFAULT 0,
    "parent_id" INT REFERENCES "docs" ("id") ON DELETE CASCADE,
    "updated_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL,
    "slug" VARCHAR(100) NOT NULL DEFAULT '',
    "summary" TEXT,
    "subtitles" JSON NOT NULL DEFAULT '[]'
);
CREATE UNIQUE INDEX IF NOT EXISTS "uid_docs_parent__f589ab" ON "docs" ("parent_id", "slug");
CREATE TABLE IF NOT EXISTS "revisions" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "markdown" TEXT NOT NULL,
    "html" TEXT NOT NULL,
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "created_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL,
    "doc_id" INT NOT NULL REFERENCES "docs" ("id") ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS "shareable_links" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "token" VARCHAR(64) NOT NULL UNIQUE,
    "expires_at" TIMESTAMP,
    "last_accessed_at" TIMESTAMP,
    "access_count" INT NOT NULL DEFAULT 0,
    "created_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL,
    "doc_id" INT NOT NULL REFERENCES "docs" ("id") ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS "idx_shareable_l_token_1b28b0" ON "shareable_links" ("token");
CREATE TABLE IF NOT EXISTS "uploads" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "filename" VARCHAR(256) NOT NULL,
    "content_type" VARCHAR(128) NOT NULL,
    "size" INT NOT NULL,
    "public" INT NOT NULL DEFAULT 0,
    "storage_path" VARCHAR(256) NOT NULL UNIQUE,
    "created_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL,
    "doc_id" INT REFERENCES "docs" ("id") ON DELETE SET NULL
);
CREATE TABLE IF NOT EXISTS "settings" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "key" VARCHAR(50) NOT NULL PRIMARY KEY,
    "value" TEXT NOT NULL
);
`

// baseline creates the schema in a new database, and takes over
// databases created by the Python version of Gnotus, whose migration tool
// (aerich) must have applied all of its migrations.
func baseline(ctx context.Context, tx *sql.Tx) error {
	version, err := aerichVersion(ctx, tx)
	if err != nil {
		return err
	}
	if version > 0 && version < lastAerichVersion {
		return fmt.Errorf("the database was last migrated by an older Python version of Gnotus "+
			"(migration %d of %d); start the last Python release of Gnotus once to apply "+
			"its remaining migrations, then start this version", version, lastAerichVersion)
	}
	if _, err := tx.ExecContext(ctx, BaselineSchema); err != nil {
		return err
	}
	// Every site has a home page
	now := time.Now().UTC().Format(timeLayout)
	_, err = tx.ExecContext(ctx, `INSERT INTO "docs"
    ("title", "slug", "urlpath", "public", "subtitles", "markdown", "html", "order", "created_at", "updated_at")
SELECT 'Home', '', '/', 1, '[]', '', '', 0, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM "docs" WHERE "parent_id" IS NULL)`, now, now)
	return err
}

// lastAerichVersion is the number of the last migration of the Python
// version of Gnotus, whose schema the Go version starts from.
const lastAerichVersion = 18

// aerichVersion gets the number of the last migration applied by the
// Python version's migration tool, or 0 if it wasn't used.
func aerichVersion(ctx context.Context, tx *sql.Tx) (int, error) {
	var exists int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'aerich'`,
	).Scan(&exists); err != nil || exists == 0 {
		return 0, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT version FROM aerich`)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	latest := 0
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return 0, err
		}
		number, _, _ := strings.Cut(version, "_")
		if n, err := strconv.Atoi(number); err == nil && n > latest {
			latest = n
		}
	}
	return latest, rows.Err()
}
