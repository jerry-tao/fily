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

// Keep the content generation independent of the derived metadata stamp.
// Invalidations must also survive a restart with the disk cache intact.
func init() {
	AddMigrations(2026121301, func(db *sql.DB) error {
		var exists bool
		if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('music_index') WHERE name='generation')").Scan(&exists); err != nil || exists {
			return err
		}
		_, err := db.Exec("ALTER TABLE music_index ADD COLUMN generation TEXT NOT NULL DEFAULT ''")
		return err
	})
}
