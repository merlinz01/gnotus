// Package migrations has the database schema migrations, which
// store.DB.Migrate applies.
package migrations

import (
	"context"
	"database/sql"
)

// A Migration changes the schema in a transaction.
type Migration struct {
	Version int
	Name    string
	Up      func(ctx context.Context, tx *sql.Tx) error
}

// All has the migrations, applied in order. Add new migrations at the end,
// each in its own file, and never change one that has been released.
var All = []Migration{
	{1, "baseline", baseline},
}

// Timestamps are stored as text like "2025-06-14 22:50:45.397159+00:00".
// Migrations keep their own copy of the format so that released migrations
// don't change with the store package.
const timeLayout = "2006-01-02 15:04:05.000000-07:00"
