package store

import (
	"context"

	"github.com/merlinz01/gnotus/internal/store/migrations"
)

// Migrate brings the database schema up to date.
func (db *DB) Migrate(ctx context.Context) error {
	return migrations.Run(ctx, db.DB)
}
