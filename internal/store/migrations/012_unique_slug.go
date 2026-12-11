package migrations

// Ported from 12_20260114204817_update.py.
const m12SQL = `
CREATE UNIQUE INDEX "uid_docs_parent__f589ab" ON "docs" ("parent_id", "slug");
`

// m12State is the models state aerich recorded for 12_20260114204817_update.py.
const m12State = "" +
	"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" +
	"ToKY/TZlREU9TSlH+8HTlCUc0PUvL8//A7lnx8Q="
