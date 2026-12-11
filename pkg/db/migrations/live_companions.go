package migrations

import "database/sql"

func init() { AddMigrations(5, migrateLiveCompanions) }

func migrateLiveCompanions(db *sql.DB) error {
	// Earlier scans could match the HEIC itself when its path used uppercase
	// and the index stored a lowercase extension. Use the indexed sibling paths.
	_, err := db.Exec(`UPDATE photos SET live = 0 WHERE live = 1 AND video = 0 AND file_id IN (
		SELECT still.id FROM files still
		WHERE lower(still.ext) = '.heic' AND NOT EXISTS (
			SELECT 1 FROM files clip WHERE clip.bucket_id = still.bucket_id AND clip.is_dir = 0
			  AND clip.path IN (substr(still.path, 1, length(still.path) - 5) || '.mov',
			                    substr(still.path, 1, length(still.path) - 5) || '.MOV')
		)
	)`)
	return err
}
