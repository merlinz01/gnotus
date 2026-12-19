package migrations

// Links users to their accounts at the OpenID Connect provider, by the
// provider's unchanging ID for the account
const m22SQL = `CREATE TABLE "oidc_identities" (
    "id" INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL,
    "user_id" INT NOT NULL REFERENCES "users" ("id") ON DELETE CASCADE,
    "issuer" VARCHAR(255) NOT NULL,
    "subject" VARCHAR(255) NOT NULL,
    "created_at" TIMESTAMP NOT NULL,
    UNIQUE ("issuer", "subject"),
    UNIQUE ("user_id", "issuer")
)`
