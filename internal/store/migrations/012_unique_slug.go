package migrations

// Ported from 12_20260114204817_update.py.
const m12SQL = `
CREATE UNIQUE INDEX "uid_docs_parent__f589ab" ON "docs" ("parent_id", "slug");
`
