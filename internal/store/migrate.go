package store

import (
	"context"
	"errors"

	"github.com/merlinz01/gnotus/internal/store/migrations"
)

// Migrate brings the database schema up to date. Before changing an existing
// database, it copies it to a file next to it named like
// gnotus.db.backup-20260102-150405.
func (db *DB) Migrate(ctx context.Context) error {
	return migrations.Run(ctx, db.DB, db.backupPath())
}

// backupPath gets a backup's path, next to the database and named like
// gnotus.db.backup-20260102-150405, or empty for an in-memory database.
func (db *DB) backupPath() string {
	if db.path == "" {
		return ""
	}
	return db.path + ".backup-" + db.now().Format("20060102-150405")
}

// Backup makes a consistent copy of the database, even while the server is
// using it, at the path, or if it's empty, next to the database. It gets the
// copy's path, and fails if the file exists.
func (db *DB) Backup(ctx context.Context, path string) (string, error) {
	if path == "" {
		path = db.backupPath()
		if path == "" {
			return "", errors.New("an in-memory database can't be backed up next to itself")
		}
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return "", err
	}
	return path, nil
}
