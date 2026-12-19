package migrations

// Ported from 8_20250701154654_update.py.
const m08SQL = `
CREATE TABLE IF NOT EXISTS "uploads" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "filename" VARCHAR(256) NOT NULL,
    "content_type" VARCHAR(128) NOT NULL,
    "size" INT NOT NULL,
    "public" INT NOT NULL DEFAULT 0,
    "storage_path" VARCHAR(256) NOT NULL UNIQUE,
    "created_by_id" INT REFERENCES "users" ("id") ON DELETE SET NULL
) /* Model representing an uploaded file. */;
`
