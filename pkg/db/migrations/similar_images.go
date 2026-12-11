package migrations

import "database/sql"

func init() {
	AddMigrations(12, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS image_fingerprints (
			file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
			signature BLOB NOT NULL
		);
		CREATE TRIGGER IF NOT EXISTS invalidate_image_fingerprint AFTER UPDATE OF size,mod_time,mod ON files BEGIN
			DELETE FROM image_fingerprints WHERE file_id=NEW.id;
		END;
		CREATE TABLE IF NOT EXISTS similar_image_reports (
			notification_id INTEGER PRIMARY KEY REFERENCES notifications(id) ON DELETE CASCADE,
			groups_json TEXT NOT NULL
		);`)
		return err
	})
}
