package migrations

import "database/sql"

func init() { AddMigrations(2026121601, migrateAPITokens) }

func migrateAPITokens(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS api_tokens (
		id INTEGER PRIMARY KEY,
		account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		name TEXT NOT NULL CHECK(name <> ''),
		prefix TEXT NOT NULL,
		token_hash BLOB NOT NULL UNIQUE,
		permission TEXT NOT NULL CHECK(permission IN ('read', 'write')),
		expires_at INTEGER,
		last_used_at INTEGER,
		created_at INTEGER NOT NULL,
		revoked_at INTEGER
	);
	CREATE INDEX IF NOT EXISTS idx_api_tokens_account_id ON api_tokens(account_id);`)
	return err
}
