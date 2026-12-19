package migrations

// Ported from 10_20260114144251_add_doc_to_uploads.py.
const m10SQL = `
ALTER TABLE "uploads" ADD "doc_id" INT REFERENCES "docs" ("id") ON DELETE SET NULL;
`
