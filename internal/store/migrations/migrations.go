// Package migrations has the database schema migrations.
//
// The first ones are ports of the Python version's aerich migrations. Like
// aerich, they are recorded in the "aerich" table, so a migration is applied
// only if neither version of Gnotus has applied it yet, and a database can
// be moved between the two versions.
package migrations

import (
	"bytes"
	"compress/zlib"
	"context"
	"database/sql"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
)

// A Migration changes the schema in a transaction.
type Migration struct {
	// Version is the migration's number, which orders the migrations.
	Version int
	// Name is recorded in the aerich table, like aerich's migration file names.
	Name string
	Up   func(ctx context.Context, tx *sql.Tx) error
	// State is aerich's compressed description of the Python models after
	// the migration, recorded so that aerich can generate later migrations.
	// Migrations written for the Go version leave it empty.
	State string
}

// All has the migrations, applied in order. Add new migrations at the end,
// each in its own file, with the next version number, and never change one
// that has been released.
var All = []Migration{
	{Version: 6, Name: "6_20250612183301_None.py", Up: execSQL(m06SQL), State: m06State},
	{Version: 7, Name: "7_20250620073222_update.py", Up: execSQL(m07SQL), State: m07State},
	{Version: 8, Name: "8_20250701154654_update.py", Up: execSQL(m08SQL), State: m08State},
	{Version: 9, Name: "9_20251211134605_update.py", Up: execSQL(m09SQL), State: m09State},
	{Version: 10, Name: "10_20260114144251_add_doc_to_uploads.py", Up: execSQL(m10SQL), State: m10State},
	{Version: 11, Name: "11_20260114201936_add_slug_field.py", Up: m11, State: m11State},
	{Version: 12, Name: "12_20260114204817_update.py", Up: execSQL(m12SQL), State: m12State},
	{Version: 13, Name: "13_20260115174114_add_home_page.py", Up: execSQL(m13SQL), State: m13State},
	{Version: 14, Name: "14_20260115190325_reparent_toplevel_to_home.py", Up: execSQL(m14SQL), State: m14State},
	{Version: 15, Name: "15_20260115192758_urlpath_leading_slash.py", Up: execSQL(m15SQL), State: m15State},
	{Version: 16, Name: "16_20260116154103_update.py", Up: execSQL(m16SQL), State: m16State},
	{Version: 17, Name: "17_20261017163005_doc_summary.py", Up: execSQL(m17SQL), State: m17State},
	{Version: 18, Name: "18_20261017202047_doc_subtitles.py", Up: execSQL(m18SQL), State: m18State},
}

// app is the aerich app name the migrations are recorded under.
const app = "gnotus"

func execSQL(query string) func(ctx context.Context, tx *sql.Tx) error {
	return func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query)
		return err
	}
}

// Run applies the migrations that haven't been applied yet.
func Run(ctx context.Context, db *sql.DB) error {
	return run(ctx, db, All)
}

func run(ctx context.Context, db *sql.DB, migrations []Migration) error {
	// The first migration also creates this table, as aerich did
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS "aerich" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "version" VARCHAR(255) NOT NULL,
    "app" VARCHAR(100) NOT NULL,
    "content" JSON NOT NULL
)`); err != nil {
		return fmt.Errorf("creating migrations table: %w", err)
	}
	applied, err := appliedVersions(ctx, db)
	if err != nil {
		return err
	}
	for _, m := range migrations {
		if applied[m.Version] {
			continue
		}
		if err := apply(ctx, db, m); err != nil {
			return fmt.Errorf("applying migration %s: %w", m.Name, err)
		}
		slog.Info("Applied database migration", "name", m.Name)
	}
	return nil
}

// appliedVersions gets the numbers of the migrations recorded in the aerich
// table, which are the numbers at the start of the names.
func appliedVersions(ctx context.Context, db *sql.DB) (map[int]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT "version" FROM "aerich" WHERE "app" = ?`, app)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := map[int]bool{}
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

func apply(ctx context.Context, db *sql.DB, m Migration) error {
	content := "{}"
	if m.State != "" {
		var err error
		if content, err = decodeState(m.State); err != nil {
			return err
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := m.Up(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO "aerich" ("version", "app", "content") VALUES (?, ?, ?)`,
		m.Name, app, content); err != nil {
		return err
	}
	return tx.Commit()
}

// decodeState decodes aerich's base64 zlib-compressed models state.
func decodeState(state string) (string, error) {
	compressed, err := base64.StdEncoding.DecodeString(state)
	if err != nil {
		return "", err
	}
	r, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", err
	}
	defer r.Close()
	content, err := io.ReadAll(r)
	return string(content), err
}
