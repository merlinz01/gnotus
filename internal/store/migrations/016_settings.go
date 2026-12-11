package migrations

// Ported from 16_20260116154103_update.py.
const m16SQL = `
CREATE TABLE IF NOT EXISTS "settings" (
    "created_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "updated_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
    "key" VARCHAR(50) NOT NULL PRIMARY KEY,
    "value" TEXT NOT NULL
) /* Model representing a system setting. */;
`
