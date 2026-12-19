package migrations

import (
	"context"
	"database/sql"

	"github.com/merlinz01/gnotus/internal/markdown"
)

// The documents are searched with SQLite's full-text search in place of
// Meilisearch. The index reads its text from the docs table, and the
// triggers keep it up to date with every change to the documents.
const m20SQL = `
CREATE VIRTUAL TABLE "docs_search" USING fts5(
    "title", "slug", "search_text",
    content = 'docs', content_rowid = 'id',
    tokenize = 'unicode61 remove_diacritics 2'
);
CREATE VIRTUAL TABLE "docs_search_vocab" USING fts5vocab("docs_search", 'row');
CREATE TRIGGER "docs_search_insert" AFTER INSERT ON "docs" BEGIN
    INSERT INTO "docs_search" ("rowid", "title", "slug", "search_text")
    VALUES (new."id", new."title", new."slug", new."search_text");
END;
CREATE TRIGGER "docs_search_delete" AFTER DELETE ON "docs" BEGIN
    INSERT INTO "docs_search" ("docs_search", "rowid", "title", "slug", "search_text")
    VALUES ('delete', old."id", old."title", old."slug", old."search_text");
END;
CREATE TRIGGER "docs_search_update" AFTER UPDATE OF "title", "slug", "search_text" ON "docs" BEGIN
    INSERT INTO "docs_search" ("docs_search", "rowid", "title", "slug", "search_text")
    VALUES ('delete', old."id", old."title", old."slug", old."search_text");
    INSERT INTO "docs_search" ("rowid", "title", "slug", "search_text")
    VALUES (new."id", new."title", new."slug", new."search_text");
END;
INSERT INTO "docs_search" ("docs_search") VALUES ('rebuild');
`

func m20(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE "docs" ADD "search_text" TEXT NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT "id", "html" FROM "docs"`)
	if err != nil {
		return err
	}
	texts := map[int64]string{}
	for rows.Next() {
		var id int64
		var html string
		if err := rows.Scan(&id, &html); err != nil {
			rows.Close()
			return err
		}
		texts[id] = markdown.IndexText(html)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for id, text := range texts {
		if _, err := tx.ExecContext(ctx,
			`UPDATE "docs" SET "search_text" = ? WHERE "id" = ?`, text, id); err != nil {
			return err
		}
	}
	// The index is built from the documents, so it's created after their text is set
	_, err = tx.ExecContext(ctx, m20SQL)
	return err
}
