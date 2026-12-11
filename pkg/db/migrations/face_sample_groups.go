package migrations

import "database/sql"

func init() { AddMigrations(3, migrateFaceSampleGroups) }

func migrateFaceSampleGroups(db *sql.DB) error {
	// group_id records the historical group, whose faces row is retired on merge.
	// The current owner is always face_recognition.face_id. Existing observations
	// without a row use their current owner as their original group.
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS face_sample_groups (
		sample_id INTEGER PRIMARY KEY REFERENCES face_recognition(id) ON DELETE CASCADE,
		group_id INTEGER NOT NULL,
		merge_reference INTEGER NOT NULL DEFAULT 0 CHECK(merge_reference IN (0,1))
	)`)
	return err
}
