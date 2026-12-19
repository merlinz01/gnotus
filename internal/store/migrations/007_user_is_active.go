package migrations

// Ported from 7_20250620073222_update.py.
const m07SQL = `
ALTER TABLE "users" ADD "is_active" INT NOT NULL DEFAULT 1;
`
