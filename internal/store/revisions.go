package store

import (
	"context"
	"database/sql"
	"errors"
)

const revisionColumns = `"revisions"."id", "revisions"."doc_id", "revisions"."markdown", "revisions"."html",
"revisions"."created_by_id", "revisions"."created_at", "users"."username"`

const revisionFrom = ` FROM "revisions" LEFT JOIN "users" ON "users"."id" = "revisions"."created_by_id"`

func scanRevision(row interface{ Scan(...any) error }) (*Revision, error) {
	var r Revision
	var createdByID sql.NullInt64
	var username sql.NullString
	err := row.Scan(&r.ID, &r.DocID, &r.Markdown, &r.HTML, &createdByID,
		scanTime(&r.CreatedAt), &username)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	r.CreatedByID = int64Ptr(createdByID)
	if r.CreatedByID != nil && username.Valid {
		r.CreatedBy = &User{ID: *r.CreatedByID, Username: username.String}
	}
	return &r, nil
}

func (db *DB) createRevision(ctx context.Context, q querier, r *Revision) error {
	r.CreatedAt = db.now()
	res, err := q.ExecContext(ctx, `INSERT INTO "revisions" ("doc_id", "markdown", "html", "created_by_id", "created_at")
VALUES (?, ?, ?, ?, ?)`, r.DocID, r.Markdown, r.HTML, nullInt64(r.CreatedByID), formatTime(r.CreatedAt))
	if err != nil {
		return err
	}
	r.ID, err = res.LastInsertId()
	return err
}

// CreateRevision saves a revision, setting its ID and creation time.
func (db *DB) CreateRevision(ctx context.Context, r *Revision) error {
	return db.createRevision(ctx, db, r)
}

// RevisionByID gets a revision with its creator.
func (db *DB) RevisionByID(ctx context.Context, id int64) (*Revision, error) {
	return scanRevision(db.QueryRowContext(ctx,
		`SELECT `+revisionColumns+revisionFrom+` WHERE "revisions"."id" = ?`, id))
}

// PreviousRevision gets the revision of the same document before the revision.
func (db *DB) PreviousRevision(ctx context.Context, r *Revision) (*Revision, error) {
	created := formatTime(r.CreatedAt)
	return scanRevision(db.QueryRowContext(ctx, `SELECT `+revisionColumns+revisionFrom+`
WHERE "revisions"."doc_id" = ? AND ("revisions"."created_at" < ? OR ("revisions"."created_at" = ? AND "revisions"."id" < ?))
ORDER BY "revisions"."created_at" DESC, "revisions"."id" DESC LIMIT 1`, r.DocID, created, created, r.ID))
}

// CountRevisions counts the revisions of a document.
func (db *DB) CountRevisions(ctx context.Context, docID int64) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "revisions" WHERE "doc_id" = ?`, docID).Scan(&n)
	return n, err
}

// ListRevisions lists the revisions of a document, newest first.
// A negative limit lists all.
func (db *DB) ListRevisions(ctx context.Context, docID int64, offset, limit int) ([]*Revision, error) {
	return db.queryRevisions(ctx, `SELECT `+revisionColumns+revisionFrom+`
WHERE "revisions"."doc_id" = ? ORDER BY "revisions"."created_at" DESC, "revisions"."id" DESC LIMIT ? OFFSET ?`,
		docID, limit, offset)
}

// AllRevisions lists the revisions of a document, newest first.
func (db *DB) AllRevisions(ctx context.Context, docID int64) ([]*Revision, error) {
	return db.ListRevisions(ctx, docID, 0, -1)
}

func (db *DB) queryRevisions(ctx context.Context, query string, args ...any) ([]*Revision, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var revisions []*Revision
	for rows.Next() {
		r, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		revisions = append(revisions, r)
	}
	return revisions, rows.Err()
}
