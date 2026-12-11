package migrations

import "database/sql"

func init() { AddMigrations(6, migrateBucketMarker) }

func migrateBucketMarker(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Only assign expected identities here. An offline mount may look like an
	// empty source directory during upgrade.
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info('buckets') WHERE name = 'marker_id')`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		if _, err := tx.Exec(`ALTER TABLE buckets ADD COLUMN marker_id TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`
		UPDATE buckets SET marker_id = lower(hex(randomblob(16))) WHERE marker_id = '';
		CREATE UNIQUE INDEX IF NOT EXISTS buckets_marker_id ON buckets(marker_id);
	`); err != nil {
		return err
	}
	return tx.Commit()
}
