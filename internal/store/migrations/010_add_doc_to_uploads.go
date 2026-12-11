package migrations

// Ported from 10_20260114144251_add_doc_to_uploads.py.
const m10SQL = `
ALTER TABLE "uploads" ADD "doc_id" INT REFERENCES "docs" ("id") ON DELETE SET NULL;
`

// m10State is the models state aerich recorded for 10_20260114144251_add_doc_to_uploads.py.
const m10State = "" +
	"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"
