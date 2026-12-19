package migrations

import "database/sql"

func init() { AddMigrations(2026121901, migrateS3Credentials) }

func migrateS3Credentials(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS s3_credentials (
		id INTEGER PRIMARY KEY,
		account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		name TEXT NOT NULL CHECK(name <> ''),
		access_key_id TEXT NOT NULL UNIQUE,
		secret_access_key TEXT NOT NULL,
		permission TEXT NOT NULL CHECK(permission IN ('read', 'write')),
		expires_at INTEGER,
		last_used_at INTEGER,
		created_at INTEGER NOT NULL,
		revoked_at INTEGER
	);
	CREATE INDEX IF NOT EXISTS idx_s3_credentials_account_id ON s3_credentials(account_id);`)
	return err
}
