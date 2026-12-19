package migrations

// Ported from 14_20260115190325_reparent_toplevel_to_home.py.
const m14SQL = `
UPDATE "docs"
SET "parent_id" = (SELECT "id" FROM "docs" WHERE "urlpath" = '' AND "parent_id" IS NULL)
WHERE "parent_id" IS NULL AND "urlpath" != '';
`
