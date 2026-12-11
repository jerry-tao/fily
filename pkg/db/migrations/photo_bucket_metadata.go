package migrations

import "database/sql"

func init() { AddMigrations(7, migratePhotoBucketMetadata) }

func migratePhotoBucketMetadata(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('photos') WHERE name = 'needs_metadata_scan')`).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return tx.Commit()
	}
	// Old scans could read another bucket's copy of the same path while saving
	// the correct file ID and checksum. Keep those IDs and their album/face links.
	_, err = tx.Exec(`
		ALTER TABLE photos ADD COLUMN needs_metadata_scan INTEGER NOT NULL DEFAULT 0;
		UPDATE photos SET needs_metadata_scan = 1 WHERE video = 0 AND file_id IN (
			SELECT id FROM files WHERE is_dir = 0 AND path COLLATE NOCASE IN (
				SELECT path COLLATE NOCASE FROM files WHERE is_dir = 0
				GROUP BY path COLLATE NOCASE HAVING COUNT(DISTINCT bucket_id) > 1
			)
		);
	`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
