package store

import (
	"context"
	"database/sql"
	"errors"
)

const uploadColumns = `"id", "filename", "content_type", "size", "public", "storage_path", "created_by_id",
"doc_id", "created_at", "updated_at"`

func scanUpload(row interface{ Scan(...any) error }) (*Upload, error) {
	var u Upload
	var createdByID, docID sql.NullInt64
	err := row.Scan(&u.ID, &u.Filename, &u.ContentType, &u.Size, &u.Public, &u.StoragePath,
		&createdByID, &docID, scanTime(&u.CreatedAt), scanTime(&u.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	u.CreatedByID = int64Ptr(createdByID)
	u.DocID = int64Ptr(docID)
	return &u, nil
}

func (db *DB) queryUploads(ctx context.Context, query string, args ...any) ([]*Upload, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var uploads []*Upload
	for rows.Next() {
		u, err := scanUpload(rows)
		if err != nil {
			return nil, err
		}
		uploads = append(uploads, u)
	}
	return uploads, rows.Err()
}

// UploadByID gets an upload.
func (db *DB) UploadByID(ctx context.Context, id int64) (*Upload, error) {
	return scanUpload(db.QueryRowContext(ctx, `SELECT `+uploadColumns+` FROM "uploads" WHERE "id" = ?`, id))
}

// DocUploads gets the uploads attached to a document.
func (db *DB) DocUploads(ctx context.Context, docID int64) ([]*Upload, error) {
	return db.queryUploads(ctx, `SELECT `+uploadColumns+` FROM "uploads" WHERE "doc_id" = ?
ORDER BY "filename", "created_at"`, docID)
}

// CountUploads counts the uploads.
func (db *DB) CountUploads(ctx context.Context) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "uploads"`).Scan(&n)
	return n, err
}

// ListUploads lists uploads by filename. A negative limit lists all.
func (db *DB) ListUploads(ctx context.Context, offset, limit int) ([]*Upload, error) {
	return db.queryUploads(ctx, `SELECT `+uploadColumns+` FROM "uploads"
ORDER BY "filename", "created_at" LIMIT ? OFFSET ?`, limit, offset)
}

// CreateUpload adds an upload, setting its ID and timestamps.
func (db *DB) CreateUpload(ctx context.Context, u *Upload) error {
	u.CreatedAt = db.now()
	u.UpdatedAt = u.CreatedAt
	res, err := db.ExecContext(ctx, `INSERT INTO "uploads" ("filename", "content_type", "size", "public",
"storage_path", "created_by_id", "doc_id", "created_at", "updated_at") VALUES (`+placeholders(9)+`)`,
		u.Filename, u.ContentType, u.Size, u.Public, u.StoragePath, nullInt64(u.CreatedByID),
		nullInt64(u.DocID), formatTime(u.CreatedAt), formatTime(u.UpdatedAt))
	if err != nil {
		return err
	}
	u.ID, err = res.LastInsertId()
	return err
}

// SaveUpload saves the upload's filename, visibility and document.
func (db *DB) SaveUpload(ctx context.Context, u *Upload) error {
	u.UpdatedAt = db.now()
	_, err := db.ExecContext(ctx, `UPDATE "uploads" SET "filename" = ?, "public" = ?, "doc_id" = ?,
"updated_at" = ? WHERE "id" = ?`, u.Filename, u.Public, nullInt64(u.DocID), formatTime(u.UpdatedAt), u.ID)
	return err
}

// DeleteUpload deletes an upload's record.
func (db *DB) DeleteUpload(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM "uploads" WHERE "id" = ?`, id)
	return err
}
