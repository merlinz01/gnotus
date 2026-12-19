package migrations

// Ported from 15_20260115192758_urlpath_leading_slash.py.
const m15SQL = `
UPDATE "docs" SET "urlpath" = '/' || "urlpath" WHERE "urlpath" NOT LIKE '/%';
UPDATE "docs" SET "urlpath" = '/' WHERE "parent_id" IS NULL;
`
