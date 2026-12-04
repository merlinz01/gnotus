package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"
)

type migration struct {
	version int
	name    string
	up      func(ctx context.Context, tx *sql.Tx) error
}

// The schema migrations, applied in order. Add new migrations at the end,
// and never change one that has been released.
var migrations = []migration{
	{1, "baseline", migrateBaseline},
}

// Migrate brings the database schema up to date.
func (db *DB) Migrate(ctx context.Context) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS "gnotus_migrations" (
    "version" INTEGER PRIMARY KEY NOT NULL,
    "name" VARCHAR(255) NOT NULL,
    "applied_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
)`); err != nil {
		return fmt.Errorf("creating migrations table: %w", err)
	}
	applied := map[int]bool{}
	rows, err := db.QueryContext(ctx, `SELECT version FROM gnotus_migrations`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return err
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, m := range migrations {
		if applied[m.version] {
			continue
		}
		err := db.InTx(ctx, func(tx *sql.Tx) error {
			if err := m.up(ctx, tx); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx,
				`INSERT INTO gnotus_migrations (version, name, applied_at) VALUES (?, ?, ?)`,
				m.version, m.name, formatTime(db.now()))
			return err
		})
		if err != nil {
			return fmt.Errorf("applying migration %d (%s): %w", m.version, m.name, err)
		}
		slog.Info("Applied database migration", "version", m.version, "name", m.name)
	}
	return nil
}

// The schema as the Python version of Gnotus left it.
const baselineSchema = `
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

// migrateBaseline creates the schema in a new database, and takes over
// databases created by the Python version of Gnotus, whose migration tool
// (aerich) must have applied all of its migrations.
func migrateBaseline(ctx context.Context, tx *sql.Tx) error {
	version, err := aerichVersion(ctx, tx)
	if err != nil {
		return err
	}
	if version > 0 && version < lastAerichVersion {
		return fmt.Errorf("the database was last migrated by an older Python version of Gnotus "+
			"(migration %d of %d); start the last Python release of Gnotus once to apply "+
			"its remaining migrations, then start this version", version, lastAerichVersion)
	}
	if _, err := tx.ExecContext(ctx, baselineSchema); err != nil {
		return err
	}
	// Every site has a home page
	now := formatTime(time.Now())
	_, err = tx.ExecContext(ctx, `INSERT INTO "docs"
    ("title", "slug", "urlpath", "public", "subtitles", "markdown", "html", "order", "created_at", "updated_at")
SELECT 'Home', '', '/', 1, '[]', '', '', 0, ?, ?
WHERE NOT EXISTS (SELECT 1 FROM "docs" WHERE "parent_id" IS NULL)`, now, now)
	return err
}
