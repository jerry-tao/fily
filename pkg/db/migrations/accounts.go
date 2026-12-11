package migrations

import "database/sql"

func init() { AddMigrations(8, migrateAccounts) }

func migrateAccounts(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS accounts (
		id INTEGER PRIMARY KEY,
		username TEXT NOT NULL UNIQUE CHECK(username <> ''),
		password_hash TEXT NOT NULL,
		is_admin BOOLEAN NOT NULL DEFAULT 0 CHECK(is_admin IN (0, 1))
	);
	CREATE TABLE IF NOT EXISTS account_sessions (
		token_hash BLOB PRIMARY KEY NOT NULL,
		account_id INTEGER NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
		expires_at INTEGER NOT NULL
	);`)
	return err
}
