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

// m09State is the models state aerich recorded for 9_20251211134605_update.py.
const m09State = "" +
	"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" +
	"oj+Yp7L94IN5JQLQzW8vj/8DEs89SA=="
