package migrations

// Ported from 13_20260115174114_add_home_page.py.
const m13SQL = `
INSERT INTO "docs" ("title", "slug", "urlpath", "public", "metadata", "markdown", "html", "order", "created_at", "updated_at", "parent_id", "updated_by_id")
SELECT 'Home', '', '', TRUE, '{"subtitles": []}', '', '', 0, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, NULL, NULL
WHERE NOT EXISTS (SELECT 1 FROM "docs" WHERE "urlpath" = '' AND "parent_id" IS NULL);
`

// m13State is the models state aerich recorded for 13_20260115174114_add_home_page.py.
const m13State = "" +
	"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" +
	"81+lTKjoRynVRykruJ7bX1ju/wfOUMMi"
