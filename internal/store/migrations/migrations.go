// Package migrations has the database schema migrations.
//
// The first ones are ports of the Python version's aerich migrations. The
// Python version recorded the migrations it applied in the "aerich" table,
// so a ported migration changes nothing if that table records it.
package migrations

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"
)

// A Migration changes the schema in a transaction.
type Migration struct {
	// Version is the migration's number, which orders the migrations.
	Version int
	Name    string
	// Aerich is the name of the Python version's migration this one was
	// ported from, if any. The ported migrations keep its number.
	Aerich string
	Up     func(ctx context.Context, tx *sql.Tx) error
}

// All has the migrations, applied in order. Add new migrations at the end,
// each in its own file, with the next version number, and never change one
// that has been released.
var All = []Migration{
	{Version: 6, Name: "initial", Aerich: "6_20250612183301_None.py", Up: execSQL(m06SQL)},
	{Version: 7, Name: "user_is_active", Aerich: "7_20250620073222_update.py", Up: execSQL(m07SQL)},
	{Version: 8, Name: "uploads", Aerich: "8_20250701154654_update.py", Up: execSQL(m08SQL)},
	{Version: 9, Name: "shareable_links", Aerich: "9_20251211134605_update.py", Up: execSQL(m09SQL)},
	{Version: 10, Name: "add_doc_to_uploads", Aerich: "10_20260114144251_add_doc_to_uploads.py", Up: execSQL(m10SQL)},
	{Version: 11, Name: "add_slug_field", Aerich: "11_20260114201936_add_slug_field.py", Up: m11},
	{Version: 12, Name: "unique_slug", Aerich: "12_20260114204817_update.py", Up: execSQL(m12SQL)},
	{Version: 13, Name: "add_home_page", Aerich: "13_20260115174114_add_home_page.py", Up: execSQL(m13SQL)},
	{Version: 14, Name: "reparent_toplevel_to_home", Aerich: "14_20260115190325_reparent_toplevel_to_home.py", Up: execSQL(m14SQL)},
	{Version: 15, Name: "urlpath_leading_slash", Aerich: "15_20260115192758_urlpath_leading_slash.py", Up: execSQL(m15SQL)},
	{Version: 16, Name: "settings", Aerich: "16_20260116154103_update.py", Up: execSQL(m16SQL)},
	{Version: 17, Name: "doc_summary", Aerich: "17_20261017163005_doc_summary.py", Up: execSQL(m17SQL)},
	{Version: 18, Name: "doc_subtitles", Aerich: "18_20261017202047_doc_subtitles.py", Up: execSQL(m18SQL)},
	{Version: 19, Name: "drop_aerich", Up: execSQL(m19SQL)},
	{Version: 20, Name: "search", Up: m20},
	{Version: 21, Name: "session_version", Up: execSQL(m21SQL)},
	{Version: 22, Name: "oidc_identities", Up: execSQL(m22SQL)},
}

// Timestamps are stored as text like "2025-06-14 22:50:45.397159+00:00".
// Migrations keep their own copy of the format so that released migrations
// don't change with the store package.
const timeLayout = "2006-01-02 15:04:05.000000-07:00"

func execSQL(query string) func(ctx context.Context, tx *sql.Tx) error {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}
}

// Run applies the migrations that haven't been applied yet. If there are
// any to apply to an existing database and backupPath isn't empty, it first
// copies the database to backupPath.
func Run(ctx context.Context, db *sql.DB, backupPath string) error {
	return run(ctx, db, All, backupPath)
}

func run(ctx context.Context, db *sql.DB, migrations []Migration, backupPath string) error {
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}
	var pending []Migration
	for _, m := range migrations {
		if !applied[m.Version] {
			pending = append(pending, m)
		}
	}
	if len(pending) == 0 {
		return nil
	}
	if backupPath != "" {
		if err := backup(ctx, db, backupPath); err != nil {
			return fmt.Errorf("backing up the database to %s before migrating it: %w", backupPath, err)
		}
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS "gnotus_migrations" (
    "version" INTEGER PRIMARY KEY NOT NULL,
    "name" VARCHAR(255) NOT NULL,
    "applied_at" TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
)`); err != nil {
		return fmt.Errorf("creating migrations table: %w", err)
	}
	appliedByPython, err := aerichVersions(ctx, db)
	if err != nil {
		return err
	}
	for _, m := range pending {
		skip := m.Aerich != "" && appliedByPython[m.Version]
		if err := apply(ctx, db, m, skip); err != nil {
			return fmt.Errorf("applying migration %d (%s): %w", m.Version, m.Name, err)
		}
		if skip {
			slog.Info("Recorded database migration applied by the Python version", "version", m.Version, "name", m.Name)
		} else {
			slog.Info("Applied database migration", "version", m.Version, "name", m.Name)
		}
	}
	return nil
}

// backup copies the database to the path, unless it's a new database.
func backup(ctx context.Context, db *sql.DB, path string) error {
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
		return err
	}
	if tables == 0 {
		return nil
	}
	// Makes a consistent copy, and fails if the file exists
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return err
	}
	slog.Info("Backed up the database before migrating it", "path", path)
	return nil
}

func appliedVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	applied := map[int]bool{}
	if exists, err := tableExists(ctx, db, "gnotus_migrations"); err != nil || !exists {
		return applied, err
	}
	rows, err := db.QueryContext(ctx, `SELECT "version" FROM "gnotus_migrations"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v int
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		applied[v] = true
	}
	return applied, rows.Err()
}

// aerichVersions gets the numbers of the migrations the Python version
// recorded in the aerich table, which start its migrations' names.
func aerichVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	applied := map[int]bool{}
	if exists, err := tableExists(ctx, db, "aerich"); err != nil || !exists {
		return applied, err
	}
	rows, err := db.QueryContext(ctx, `SELECT "version" FROM "aerich" WHERE "app" = 'gnotus'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		number, _, _ := strings.Cut(name, "_")
		if n, err := strconv.Atoi(number); err == nil {
			applied[n] = true
		}
	}
	return applied, rows.Err()
}

func tableExists(ctx context.Context, db *sql.DB, name string) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name).Scan(&n)
	return n > 0, err
}

// apply applies the migration, or only records it if skip is set.
func apply(ctx context.Context, db *sql.DB, m Migration, skip bool) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if !skip {
		if err := m.Up(ctx, tx); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO "gnotus_migrations" ("version", "name", "applied_at") VALUES (?, ?, ?)`,
		m.Version, m.Name, time.Now().UTC().Format(timeLayout)); err != nil {
		return err
	}
	return tx.Commit()
}
