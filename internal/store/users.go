package store

import (
	"context"
	"database/sql"
	"errors"
)

const userColumns = `"id", "username", "password_hash", "role", "is_active", "created_at", "updated_at"`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.IsActive,
		scanTime(&u.CreatedAt), scanTime(&u.UpdatedAt))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

// UserByID gets a user.
func (db *DB) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM "users" WHERE "id" = ?`, id))
}

// UserByUsername gets a user.
func (db *DB) UserByUsername(ctx context.Context, username string) (*User, error) {
	return scanUser(db.QueryRowContext(ctx,
		`SELECT `+userColumns+` FROM "users" WHERE "username" = ?`, username))
}

// UsernameTaken reports whether a user other than excludeID has the username.
func (db *DB) UsernameTaken(ctx context.Context, username string, excludeID int64) (bool, error) {
	var n int
	err := db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM "users" WHERE "username" = ? AND "id" != ?`, username, excludeID,
	).Scan(&n)
	return n > 0, err
}

// CreateUser adds a user, setting its ID and timestamps.
func (db *DB) CreateUser(ctx context.Context, u *User) error {
	u.CreatedAt = db.now()
	u.UpdatedAt = u.CreatedAt
	res, err := db.ExecContext(ctx,
		`INSERT INTO "users" ("username", "password_hash", "role", "is_active", "created_at", "updated_at")
VALUES (?, ?, ?, ?, ?, ?)`,
		u.Username, u.PasswordHash, u.Role, u.IsActive, formatTime(u.CreatedAt), formatTime(u.UpdatedAt))
	if err != nil {
		return err
	}
	u.ID, err = res.LastInsertId()
	return err
}

// SaveUser saves the user's username, role and active status.
func (db *DB) SaveUser(ctx context.Context, u *User) error {
	u.UpdatedAt = db.now()
	_, err := db.ExecContext(ctx,
		`UPDATE "users" SET "username" = ?, "role" = ?, "is_active" = ?, "updated_at" = ? WHERE "id" = ?`,
		u.Username, u.Role, u.IsActive, formatTime(u.UpdatedAt), u.ID)
	return err
}

// SetPasswordHash saves the user's password hash.
func (db *DB) SetPasswordHash(ctx context.Context, u *User, hash string) error {
	u.PasswordHash = hash
	_, err := db.ExecContext(ctx, `UPDATE "users" SET "password_hash" = ? WHERE "id" = ?`, hash, u.ID)
	return err
}

// DeleteUser deletes a user. Their documents, revisions, uploads and share
// links are kept without a user.
func (db *DB) DeleteUser(ctx context.Context, id int64) error {
	_, err := db.ExecContext(ctx, `DELETE FROM "users" WHERE "id" = ?`, id)
	return err
}

// CountUsers counts the users.
func (db *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM "users"`).Scan(&n)
	return n, err
}

// ListUsers lists users by username. A negative limit lists all.
func (db *DB) ListUsers(ctx context.Context, offset, limit int) ([]*User, error) {
	rows, err := db.QueryContext(ctx,
		`SELECT `+userColumns+` FROM "users" ORDER BY "username" LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var users []*User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}
