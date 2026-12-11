package migrations

// Ported from 18_20261017202047_doc_subtitles.py.
const m18SQL = `
ALTER TABLE "docs" ADD "subtitles" JSON NOT NULL DEFAULT '[]';
UPDATE "docs" SET "subtitles" = COALESCE(JSON_EXTRACT("metadata", '$.subtitles'), '[]');
ALTER TABLE "docs" DROP COLUMN "metadata";
`

// m18State is the models state aerich recorded for 18_20261017202047_doc_subtitles.py.
const m18State = "" +
	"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"
