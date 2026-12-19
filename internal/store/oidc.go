package store

import (
	"context"
	"database/sql"
	"errors"
)

// UserByOIDCSubject gets the user linked to an account at an OpenID Connect provider.
func (db *DB) UserByOIDCSubject(ctx context.Context, issuer, subject string) (*User, error) {
	return scanUser(db.QueryRowContext(ctx, `SELECT `+userColumns+` FROM "users" WHERE "id" =
(SELECT "user_id" FROM "oidc_identities" WHERE "issuer" = ? AND "subject" = ?)`, issuer, subject))
}

// OIDCSubject gets the ID of the account at an OpenID Connect provider that
// the user is linked to, or ErrNotFound.
func (db *DB) OIDCSubject(ctx context.Context, userID int64, issuer string) (string, error) {
	var subject string
	err := db.QueryRowContext(ctx, `SELECT "subject" FROM "oidc_identities" WHERE "user_id" = ? AND "issuer" = ?`,
		userID, issuer).Scan(&subject)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return subject, err
}

// LinkOIDCSubject links the user to an account at an OpenID Connect provider.
func (db *DB) LinkOIDCSubject(ctx context.Context, userID int64, issuer, subject string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO "oidc_identities" ("user_id", "issuer", "subject", "created_at")
VALUES (?, ?, ?, ?)`, userID, issuer, subject, formatTime(db.now()))
	return err
}
