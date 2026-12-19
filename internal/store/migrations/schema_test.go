package migrations

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "update testdata/schema.txt")

// TestSchema checks the schema the migrations make against
// testdata/schema.txt, for a new database and for databases the Python
// version left at each of its migrations. After changing the schema, run
// the test with -update and review the changes to the file.
func TestSchema(t *testing.T) {
	db := openDB(t)
	if err := Run(context.Background(), db, ""); err != nil {
		t.Fatal(err)
	}
	got := describeSchema(t, db)
	if *update {
		if err := os.WriteFile("testdata/schema.txt", []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/schema.txt")
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("schema of a new database differs from testdata/schema.txt (run with -update to accept):\n%s", got)
	}
	for _, m := range All {
		if m.Aerich == "" {
			continue
		}
		t.Run(fmt.Sprintf("python_%d", m.Version), func(t *testing.T) {
			db := openDB(t)
			pythonDatabase(t, db, m.Version)
			if err := Run(context.Background(), db, ""); err != nil {
				t.Fatal(err)
			}
			if got := describeSchema(t, db); got != string(want) {
				t.Fatalf("schema differs from testdata/schema.txt:\n%s", got)
			}
		})
	}
}

// describeSchema describes the tables' columns, indexes and foreign keys,
// which don't depend on how the CREATE TABLE statements were written.
func describeSchema(t *testing.T, db *sql.DB) string {
	t.Helper()
	var b strings.Builder
	tables := queryStrings(t, db, `SELECT name FROM sqlite_master
		WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	for _, table := range tables {
		fmt.Fprintf(&b, "table %s\n", table)
		var createSQL string
		if err := db.QueryRow(`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?`, table).
			Scan(&createSQL); err != nil {
			t.Fatal(err)
		}
		autoincrement := strings.Contains(strings.ToUpper(createSQL), "AUTOINCREMENT")
		eachRow(t, db, `SELECT name, type, "notnull", COALESCE(dflt_value, ''), pk FROM pragma_table_info(?) ORDER BY cid`,
			[]any{table}, func(v []string) {
				fmt.Fprintf(&b, "  column %s %s", v[0], v[1])
				if v[2] == "1" {
					b.WriteString(" NOT NULL")
				}
				if v[3] != "" {
					fmt.Fprintf(&b, " DEFAULT %s", v[3])
				}
				if v[4] != "0" {
					b.WriteString(" PRIMARY KEY")
					if autoincrement {
						b.WriteString(" AUTOINCREMENT")
					}
				}
				b.WriteString("\n")
			})
		eachRow(t, db, `SELECT name, "unique", origin, partial FROM pragma_index_list(?) ORDER BY name`,
			[]any{table}, func(v []string) {
				columns := queryStrings(t, db, `SELECT name FROM pragma_index_info(?) ORDER BY seqno`, v[0])
				name := v[0]
				if strings.HasPrefix(name, "sqlite_autoindex_") {
					// Named by position, which depends on how the table was made
					name = "(automatic)"
				}
				kind := "index"
				if v[1] == "1" {
					kind = "unique index"
				}
				fmt.Fprintf(&b, "  %s %s (%s) origin=%s partial=%s\n", kind, name, strings.Join(columns, ", "), v[2], v[3])
			})
		eachRow(t, db, `SELECT "from", "table", COALESCE("to", ''), on_update, on_delete FROM pragma_foreign_key_list(?) ORDER BY "from"`,
			[]any{table}, func(v []string) {
				fmt.Fprintf(&b, "  foreign key %s -> %s(%s) ON UPDATE %s ON DELETE %s\n", v[0], v[1], v[2], v[3], v[4])
			})
	}
	eachRow(t, db, `SELECT name, tbl_name, sql FROM sqlite_master WHERE type = 'trigger' ORDER BY name`,
		nil, func(v []string) {
			fmt.Fprintf(&b, "trigger %s on %s\n%s\n", v[0], v[1], v[2])
		})
	return b.String()
}

func eachRow(t *testing.T, db *sql.DB, query string, args []any, fn func([]string)) {
	t.Helper()
	rows, err := db.Query(query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, _ := rows.Columns()
	for rows.Next() {
		values := make([]string, len(columns))
		ptrs := make([]any, len(columns))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		fn(values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}

func queryStrings(t *testing.T, db *sql.DB, query string, args ...any) []string {
	t.Helper()
	var out []string
	eachRow(t, db, query, args, func(v []string) { out = append(out, v[0]) })
	return out
}
