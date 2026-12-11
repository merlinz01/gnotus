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

// m11State is the models state aerich recorded for 11_20260114201936_add_slug_field.py.
const m11State = "" +
	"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" +
	"lCUc0M0vL0//A0RzwMc="
