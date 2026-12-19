package migrations

import (
	"context"
	"database/sql"
	"strings"
)

// Ported from 11_20260114201936_add_slug_field.py: the slug is the last
// segment of the URL path.
func m11(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `ALTER TABLE "docs" ADD "slug" VARCHAR(100) NOT NULL DEFAULT ''`); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT "id", "urlpath" FROM "docs"`)
	if err != nil {
		return err
	}
	slugs := map[int64]string{}
	for rows.Next() {
		var id int64
		var urlpath string
		if err := rows.Scan(&id, &urlpath); err != nil {
			rows.Close()
			return err
		}
		slugs[id] = urlpath[strings.LastIndex(urlpath, "/")+1:]
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for id, slug := range slugs {
		if _, err := tx.ExecContext(ctx, `UPDATE "docs" SET "slug" = ? WHERE "id" = ?`, slug, id); err != nil {
			return err
		}
	}
	return nil
}
