package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// GetSetting decodes a setting's JSON value into dst, reporting whether it's set.
func (db *DB) GetSetting(ctx context.Context, key string, dst any) (bool, error) {
	var value string
	err := db.QueryRowContext(ctx, `SELECT "value" FROM "settings" WHERE "key" = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(value), dst)
}

// Settings gets the JSON values of all settings by key.
func (db *DB) Settings(ctx context.Context) (map[string]json.RawMessage, error) {
	rows, err := db.QueryContext(ctx, `SELECT "key", "value" FROM "settings"`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	values := map[string]json.RawMessage{}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		values[key] = json.RawMessage(value)
	}
	return values, rows.Err()
}

// SetSetting saves a setting's value as JSON.
func (db *DB) SetSetting(ctx context.Context, key string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	now := formatTime(db.now())
	_, err = db.ExecContext(ctx, `INSERT INTO "settings" ("key", "value", "created_at", "updated_at")
VALUES (?, ?, ?, ?) ON CONFLICT ("key") DO UPDATE SET "value" = excluded."value", "updated_at" = excluded."updated_at"`,
		key, string(data), now, now)
	return err
}

// DeleteSetting removes a setting, so its default is used.
func (db *DB) DeleteSetting(ctx context.Context, key string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM "settings" WHERE "key" = ?`, key)
	return err
}
