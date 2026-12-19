package migrations

// Ported from 9_20251211134605_update.py.
const m09SQL = `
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
) /* Model representing a shareable link for a document. */;
CREATE INDEX IF NOT EXISTS "idx_shareable_l_token_1b28b0" ON "shareable_links" ("token");
`
