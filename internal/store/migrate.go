package store

import (
	"context"

	"github.com/merlinz01/gnotus/internal/store/migrations"
)

// Migrate brings the database schema up to date. Before changing an existing
// database, it copies it to a file next to it named like
// gnotus.db.backup-20260102-150405.
func (db *DB) Migrate(ctx context.Context) error {
	backupPath := ""
	if db.path != "" {
		backupPath = db.path + ".backup-" + db.now().Format("20060102-150405")
	}
	return migrations.Run(ctx, db.DB, backupPath)
}
