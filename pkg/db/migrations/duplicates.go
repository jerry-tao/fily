package migrations

import "database/sql"

func init() {
	AddMigrations(10, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS duplicate_reports (
			notification_id INTEGER PRIMARY KEY REFERENCES notifications(id) ON DELETE CASCADE,
			state TEXT NOT NULL, groups_json TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_files_duplicate_content ON files(checksum, size)
			WHERE is_dir=0 AND length(checksum)>0;`)
		return err
	})
}
