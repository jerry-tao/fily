package migrations

import "database/sql"

func init() {
	AddMigrations(2026121101, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS music_sources (
 bucket_id INTEGER NOT NULL REFERENCES buckets(id) ON DELETE CASCADE,
 path TEXT NOT NULL, PRIMARY KEY(bucket_id,path));
 CREATE TABLE IF NOT EXISTS music_index (
 file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
 version TEXT NOT NULL, metadata BLOB NOT NULL);
 CREATE TABLE IF NOT EXISTS music_collections (
 account_id INTEGER PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL, contents BLOB NOT NULL);`)
		return err
	})
}
