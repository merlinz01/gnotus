package store

import (
	"context"
	"database/sql"
	"errors"
)

const shareLinkColumns = `"id", "token", "doc_id", "created_by_id", "expires_at", "last_accessed_at",
"access_count", "created_at", "updated_at"`

func scanShareLink(row interface{ Scan(...any) error }) (*ShareLink, error) {
	var l ShareLink
	var createdByID sql.NullInt64
	err := row.Scan(&l.ID, &l.Token, &l.DocID, &createdByID, scanNullTime(&l.ExpiresAt),
		scanNullTime(&l.LastAccessedAt), &l.AccessCount, scanTime(&l.CreatedAt), scanTime(&l.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	l.CreatedByID = int64Ptr(createdByID)
	return &l, nil
}

// ShareLinkByID gets a share link.
func (db *DB) ShareLinkByID(ctx context.Context, id int64) (*ShareLink, error) {
	return scanShareLink(db.QueryRowContext(ctx,
		`SELECT `+shareLinkColumns+` FROM "shareable_links" WHERE "id" = ?`, id))
}

// ShareLinkByToken gets a share link.
func (db *DB) ShareLinkByToken(ctx context.Context, token string) (*ShareLink, error) {
	return scanShareLink(db.QueryRowContext(ctx,
		`SELECT `+shareLinkColumns+` FROM "shareable_links" WHERE "token" = ?`, token))
}

// DocShareLinks lists a document's share links, newest first, optionally
// only those created by a user.
func (db *DB) DocShareLinks(ctx context.Context, docID int64, createdBy *int64) ([]*ShareLink, error) {
	query := `SELECT ` + shareLinkColumns + ` FROM "shareable_links" WHERE "doc_id" = ?`
	args := []any{docID}
	if createdBy != nil {
		query += ` AND "created_by_id" = ?`
		args = append(args, *createdBy)
	}
	rows, err := db.QueryContext(ctx, query+` ORDER BY "created_at" DESC, "id" DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []*ShareLink{}
	for rows.Next() {
		l, err := scanShareLink(rows)
		if err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

// CreateShareLink adds a share link, setting its ID and timestamps.
func (db *DB) CreateShareLink(ctx context.Context, l *ShareLink) error {
	l.CreatedAt = db.now()
	l.UpdatedAt = l.CreatedAt
	res, err := db.ExecContext(ctx, `INSERT INTO "shareable_links" ("token", "doc_id", "created_by_id",
"expires_at", "last_accessed_at", "access_count", "created_at", "updated_at") VALUES (`+placeholders(8)+`)`,
		l.Token, l.DocID, nullInt64(l.CreatedByID), formatNullTime(l.ExpiresAt),
		formatNullTime(l.LastAccessedAt), l.AccessCount, formatTime(l.CreatedAt), formatTime(l.UpdatedAt))
	if err != nil {
		return err
	}
	l.ID, err = res.LastInsertId()
	return err
}

// RecordShareLinkAccess counts an access to the share link.
func (db *DB) RecordShareLinkAccess(ctx context.Context, l *ShareLink) error {
	now := db.now()
	l.LastAccessedAt = &now
	l.AccessCount++
	_, err := db.ExecContext(ctx, `UPDATE "shareable_links" SET "last_accessed_at" = ?,
"access_count" = "access_count" + 1 WHERE "id" = ?`, formatTime(now), l.ID)
	return err
}

// DeleteShareLink deletes a share link.
func (db *DB) DeleteShareLink(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM "shareable_links" WHERE "id" = ?`, id)
	return err
}
