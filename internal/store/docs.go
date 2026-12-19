package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/merlinz01/gnotus/internal/markdown"
)

const docColumns = `"id", "parent_id", "title", "slug", "urlpath", "public", "subtitles", "markdown", "html",
"summary", "updated_by_id", "order", "created_at", "updated_at"`

func scanDoc(row interface{ Scan(...any) error }) (*Doc, error) {
	var d Doc
	var parentID, updatedByID sql.NullInt64
	var summary sql.NullString
	var subtitles string
	err := row.Scan(&d.ID, &parentID, &d.Title, &d.Slug, &d.URLPath, &d.Public, &subtitles,
		&d.Markdown, &d.HTML, &summary, &updatedByID, &d.Order,
		scanTime(&d.CreatedAt), scanTime(&d.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	d.ParentID = int64Ptr(parentID)
	d.UpdatedByID = int64Ptr(updatedByID)
	if summary.Valid {
		d.Summary = &summary.String
	}
	if err := json.Unmarshal([]byte(subtitles), &d.Subtitles); err != nil || d.Subtitles == nil {
		d.Subtitles = []Subtitle{}
	}
	return &d, nil
}

func scanDocs(rows *sql.Rows, err error) ([]*Doc, error) {
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var docs []*Doc
	for rows.Next() {
		d, err := scanDoc(rows)
		if err != nil {
			return nil, err
		}
		docs = append(docs, d)
	}
	return docs, rows.Err()
}

// DocByID gets a document.
func (db *DB) DocByID(ctx context.Context, id int64) (*Doc, error) {
	return scanDoc(db.QueryRowContext(ctx, `SELECT `+docColumns+` FROM "docs" WHERE "id" = ?`, id))
}

// DocByURLPath gets a document by its URL path, like "/guide/install".
func (db *DB) DocByURLPath(ctx context.Context, urlpath string) (*Doc, error) {
	return scanDoc(db.QueryRowContext(ctx,
		`SELECT `+docColumns+` FROM "docs" WHERE "urlpath" = ?`, urlpath))
}

// HomeDoc gets the home page.
func (db *DB) HomeDoc(ctx context.Context) (*Doc, error) {
	return scanDoc(db.QueryRowContext(ctx,
		`SELECT `+docColumns+` FROM "docs" WHERE "parent_id" IS NULL ORDER BY "id" LIMIT 1`))
}

// AllDocs gets all documents in their order, optionally only the public ones.
func (db *DB) AllDocs(ctx context.Context, publicOnly bool) ([]*Doc, error) {
	query := `SELECT ` + docColumns + ` FROM "docs"`
	if publicOnly {
		query += ` WHERE "public" = 1`
	}
	return scanDocs(db.QueryContext(ctx, query+` ORDER BY "order", "title"`))
}

// ChildDocs gets the children of a document (or the top-level documents
// for a nil parent) in their order, optionally only the public ones.
func (db *DB) ChildDocs(ctx context.Context, parentID *int64, publicOnly bool) ([]*Doc, error) {
	query := `SELECT ` + docColumns + ` FROM "docs" WHERE `
	args := []any{}
	if parentID == nil {
		query += `"parent_id" IS NULL`
	} else {
		query += `"parent_id" = ?`
		args = append(args, *parentID)
	}
	if publicOnly {
		query += ` AND "public" = 1`
	}
	return scanDocs(db.QueryContext(ctx, query+` ORDER BY "order", "title"`, args...))
}

// CountDocs counts the documents.
func (db *DB) CountDocs(ctx context.Context) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "docs"`).Scan(&n)
	return n, err
}

// SlugTaken reports whether a child of the parent other than excludeID has the slug.
func (db *DB) SlugTaken(ctx context.Context, parentID int64, slug string, excludeID int64) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM "docs" WHERE "parent_id" = ? AND "slug" = ? AND "id" != ?`,
		parentID, slug, excludeID,
	).Scan(&n)
	return n > 0, err
}

// CreateDoc adds a document, setting its ID and timestamps.
func (db *DB) CreateDoc(ctx context.Context, d *Doc) error {
	d.CreatedAt = db.now()
	d.UpdatedAt = d.CreatedAt
	subtitles, err := d.subtitlesJSON()
	if err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `INSERT INTO "docs" ("parent_id", "title", "slug", "urlpath",
"public", "subtitles", "markdown", "html", "search_text", "summary", "updated_by_id", "order",
"created_at", "updated_at")
VALUES (`+placeholders(14)+`)`,
		nullInt64(d.ParentID), d.Title, d.Slug, d.URLPath, d.Public, subtitles, d.Markdown, d.HTML,
		markdown.IndexText(d.HTML), d.Summary, nullInt64(d.UpdatedByID), d.Order, formatTime(d.CreatedAt), formatTime(d.UpdatedAt))
	if err != nil {
		return err
	}
	d.ID, err = res.LastInsertId()
	return err
}

// SaveDoc saves all of the document's fields, updating its modification time.
func (db *DB) SaveDoc(ctx context.Context, d *Doc) error {
	return db.saveDoc(ctx, db, d)
}

func (db *DB) saveDoc(ctx context.Context, q querier, d *Doc) error {
	d.UpdatedAt = db.now()
	subtitles, err := d.subtitlesJSON()
	if err != nil {
		return err
	}
	_, err = q.ExecContext(ctx, `UPDATE "docs" SET "parent_id" = ?, "title" = ?, "slug" = ?,
"urlpath" = ?, "public" = ?, "subtitles" = ?, "markdown" = ?, "html" = ?, "search_text" = ?,
"summary" = ?, "updated_by_id" = ?, "order" = ?, "updated_at" = ? WHERE "id" = ?`,
		nullInt64(d.ParentID), d.Title, d.Slug, d.URLPath, d.Public, subtitles, d.Markdown, d.HTML,
		markdown.IndexText(d.HTML), d.Summary, nullInt64(d.UpdatedByID), d.Order, formatTime(d.UpdatedAt), d.ID)
	return err
}

// SetDocSummary saves the summary of a document without changing its modification time.
func (db *DB) SetDocSummary(ctx context.Context, id int64, summary string) error {
	_, err := db.ExecContext(ctx, `UPDATE "docs" SET "summary" = ? WHERE "id" = ?`, summary, id)
	return err
}

// DeleteDoc deletes a document and its descendants, revisions and share links.
// Its uploads are kept, detached from the document.
func (db *DB) DeleteDoc(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM "docs" WHERE "id" = ?`, id)
	return err
}

// SetDocOrders saves the order of documents, by ID.
func (db *DB) SetDocOrders(ctx context.Context, orders map[int64]int) error {
	return db.InTx(ctx, func(tx *sql.Tx) error {
		for id, order := range orders {
			if _, err := tx.ExecContext(ctx,
				`UPDATE "docs" SET "order" = ? WHERE "id" = ?`, order, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// IsAncestor reports whether ancestorID is the document docID or one of its parents.
func (db *DB) IsAncestor(ctx context.Context, ancestorID, docID int64) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx, `WITH RECURSIVE "chain"("id", "parent_id") AS (
    SELECT "id", "parent_id" FROM "docs" WHERE "id" = ?
    UNION
    SELECT "docs"."id", "docs"."parent_id" FROM "docs" JOIN "chain" ON "docs"."id" = "chain"."parent_id"
)
SELECT COUNT(*) FROM "chain" WHERE "id" = ?`, docID, ancestorID).Scan(&n)
	return n > 0, err
}

// computeURLPath gets the URL path of a document from its slug and its
// parents' slugs, leaving out the home page's.
func computeURLPath(ctx context.Context, q querier, slug string, parentID *int64) (string, error) {
	segments := []string{slug}
	current := parentID
	for current != nil {
		var parent sql.NullInt64
		var parentSlug string
		err := q.QueryRowContext(ctx,
			`SELECT "parent_id", "slug" FROM "docs" WHERE "id" = ?`, *current,
		).Scan(&parent, &parentSlug)
		if err != nil {
			return "", err
		}
		if parent.Valid { // Skip the home page
			segments = append(segments, parentSlug)
		}
		current = int64Ptr(parent)
	}
	var b strings.Builder
	for _, segment := range slices.Backward(segments) {
		b.WriteString("/")
		b.WriteString(segment)
	}
	return b.String(), nil
}

// UpdateDocOptions are the changes UpdateDoc makes besides saving the document.
type UpdateDocOptions struct {
	// Update the URL paths of the document and its descendants,
	// which change when it's moved or renamed
	UpdateURLPaths bool
	// Save a revision of the content, by the user who updated the document
	SaveRevision bool
	// Give the document's uploads its visibility
	SyncUploads bool
}

// UpdateDoc saves the document and makes the other changes in a transaction.
func (db *DB) UpdateDoc(ctx context.Context, d *Doc, opts UpdateDocOptions) error {
	return db.InTx(ctx, func(tx *sql.Tx) error {
		if err := db.saveDoc(ctx, tx, d); err != nil {
			return err
		}
		if opts.UpdateURLPaths {
			urlpath, err := db.updateURLPaths(ctx, tx, d.ID, d.Slug, d.ParentID)
			if err != nil {
				return err
			}
			d.URLPath = urlpath
		}
		if opts.SyncUploads {
			if _, err := tx.ExecContext(ctx,
				`UPDATE "uploads" SET "public" = ? WHERE "doc_id" = ?`, d.Public, d.ID); err != nil {
				return err
			}
		}
		if opts.SaveRevision {
			return db.createRevision(ctx, tx, &Revision{
				DocID: d.ID, Markdown: d.Markdown, HTML: d.HTML, CreatedByID: d.UpdatedByID,
			})
		}
		return nil
	})
}

// updateURLPaths updates the URL path of a document and its descendants,
// returning the document's new path.
func (db *DB) updateURLPaths(ctx context.Context, q querier, id int64, slug string, parentID *int64) (string, error) {
	urlpath, err := computeURLPath(ctx, q, slug, parentID)
	if err != nil {
		return "", err
	}
	if _, err := q.ExecContext(ctx,
		`UPDATE "docs" SET "urlpath" = ? WHERE "id" = ?`, urlpath, id); err != nil {
		return "", err
	}
	type child struct {
		id   int64
		slug string
	}
	rows, err := q.QueryContext(ctx, `SELECT "id", "slug" FROM "docs" WHERE "parent_id" = ?`, id)
	if err != nil {
		return "", err
	}
	var children []child
	for rows.Next() {
		var c child
		if err := rows.Scan(&c.id, &c.slug); err != nil {
			rows.Close()
			return "", err
		}
		children = append(children, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	for _, c := range children {
		if _, err := db.updateURLPaths(ctx, q, c.id, c.slug, &id); err != nil {
			return "", err
		}
	}
	return urlpath, nil
}

// Descendants gets the descendants of a document.
func (db *DB) Descendants(ctx context.Context, id int64) ([]*Doc, error) {
	return scanDocs(db.QueryContext(ctx, `WITH RECURSIVE "tree"("id") AS (
    SELECT "id" FROM "docs" WHERE "parent_id" = ?
    UNION
    SELECT "docs"."id" FROM "docs" JOIN "tree" ON "docs"."parent_id" = "tree"."id"
)
SELECT `+docColumns+` FROM "docs" WHERE "id" IN (SELECT "id" FROM "tree")`, id))
}

// TreeRow is a document without its content, for building the document tree.
type TreeRow struct {
	ID       int64
	ParentID *int64
	Title    string
	URLPath  string
	Public   bool
}

// TreeRows gets all documents without their content, in their order,
// optionally only the public ones.
func (db *DB) TreeRows(ctx context.Context, publicOnly bool) ([]TreeRow, error) {
	query := `SELECT "id", "parent_id", "title", "urlpath", "public" FROM "docs"`
	if publicOnly {
		query += ` WHERE "public" = 1`
	}
	rows, err := db.QueryContext(ctx, query+` ORDER BY "order", "title"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []TreeRow
	for rows.Next() {
		var r TreeRow
		var parentID sql.NullInt64
		if err := rows.Scan(&r.ID, &parentID, &r.Title, &r.URLPath, &r.Public); err != nil {
			return nil, err
		}
		r.ParentID = int64Ptr(parentID)
		result = append(result, r)
	}
	return result, rows.Err()
}
