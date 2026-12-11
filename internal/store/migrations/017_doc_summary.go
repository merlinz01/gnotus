package migrations

// Ported from 17_20261017163005_doc_summary.py.
const m17SQL = `
ALTER TABLE "docs" ADD "summary" TEXT;
`
