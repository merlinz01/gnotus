package migrations

// Ported from 18_20261017202047_doc_subtitles.py.
const m18SQL = `
ALTER TABLE "docs" ADD "subtitles" JSON NOT NULL DEFAULT '[]';
UPDATE "docs" SET "subtitles" = COALESCE(JSON_EXTRACT("metadata", '$.subtitles'), '[]');
ALTER TABLE "docs" DROP COLUMN "metadata";
`
