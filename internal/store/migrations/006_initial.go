package migrations

// Ported from 6_20250612183301_None.py.
const m06SQL = `
CREATE TABLE IF NOT EXISTS "users" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "username" VARCHAR(50) NOT NULL UNIQUE,
    "password_hash" VARCHAR(1024) NOT NULL,
    "role" SMALLINT NOT NULL DEFAULT 1 /* USER: 1
ADMIN: 2
VIEWER: 3 */
) /* Model representing a user in the system. */;
CREATE TABLE IF NOT EXISTS "docs" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "title" VARCHAR(255) NOT NULL,
    "urlpath" VARCHAR(255) NOT NULL UNIQUE,
    "public" INT NOT NULL DEFAULT 0,
    "metadata" JSON NOT NULL,
    "markdown" TEXT NOT NULL,
    "html" TEXT NOT NULL,
    "order" INT NOT NULL DEFAULT 0,
    "parent_id" INT REFERENCES "docs" ("id") ON DELETE CASCADE,
    "updated_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL
) /* Model representing a document. */;
CREATE TABLE IF NOT EXISTS "revisions" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "markdown" TEXT NOT NULL,
    "html" TEXT NOT NULL,
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "created_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL,
    "doc_id" INT NOT NULL REFERENCES "docs" ("id") ON DELETE CASCADE
) /* Model representing a revision of a document. */;
CREATE TABLE IF NOT EXISTS "aerich" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "version" VARCHAR(255) NOT NULL,
    "app" VARCHAR(100) NOT NULL,
    "content" JSON NOT NULL
);
`

// m06State is the models state aerich recorded for 6_20250612183301_None.py.
const m06State = "" +
	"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" +
	"Nr+8PP0PES/V0Q=="
