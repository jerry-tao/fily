package migrations

import "database/sql"

func init() { AddMigrations(2026121902, migrateFileSizeIndexes) }

func migrateFileSizeIndexes(db *sql.DB) error {
	_, err := db.Exec(`
		CREATE INDEX IF NOT EXISTS idx_files_bucket_directory
			ON files(bucket_id, directory);
		CREATE INDEX IF NOT EXISTS idx_files_bucket_isdir_path_size
			ON files(bucket_id, is_dir, path, size);
	`)
	return err
}
