package migrations

import "database/sql"

func init() { AddMigrations(2026121701, migratePhotoExifFields) }

func migratePhotoExifFields(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	columns := []struct {
		name string
		ddl  string
	}{
		{"f_number", "ALTER TABLE photos ADD COLUMN f_number REAL NOT NULL DEFAULT 0"},
		{"iso", "ALTER TABLE photos ADD COLUMN iso INTEGER NOT NULL DEFAULT 0"},
		{"focal_length", "ALTER TABLE photos ADD COLUMN focal_length REAL NOT NULL DEFAULT 0"},
		{"focal_length_35mm", "ALTER TABLE photos ADD COLUMN focal_length_35mm INTEGER NOT NULL DEFAULT 0"},
	}

	added := false
	for _, col := range columns {
		var exists bool
		if err := tx.QueryRow(
			`SELECT EXISTS(SELECT 1 FROM pragma_table_info('photos') WHERE name = ?)`,
			col.name,
		).Scan(&exists); err != nil {
			return err
		}
		if exists {
			continue
		}
		if _, err := tx.Exec(col.ddl); err != nil {
			return err
		}
		added = true
	}

	if added {
		if _, err := tx.Exec(`
			UPDATE photos
			SET needs_metadata_scan = 1
			WHERE video = 0
			  AND f_number = 0
			  AND iso = 0
			  AND focal_length = 0
			  AND focal_length_35mm = 0
		`); err != nil {
			return err
		}
	}

	return tx.Commit()
}
