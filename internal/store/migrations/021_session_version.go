package migrations

// Logins carry their user's session version, and stop working when it's
// increased, as when the password is changed. Existing logins have none,
// which counts as 0, so they keep working.
const m21SQL = `ALTER TABLE "users" ADD "session_version" INTEGER NOT NULL DEFAULT 0`
