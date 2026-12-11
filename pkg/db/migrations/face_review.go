package migrations

import "database/sql"

func init() { AddMigrations(4, migrateFaceReview) }

func migrateFaceReview(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var hasTurn bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('face_features') WHERE name='turn')").Scan(&hasTurn); err != nil {
		return err
	}
	if !hasTurn {
		if _, err := tx.Exec("ALTER TABLE face_features ADD COLUMN turn REAL"); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS face_merge_dismissals(
		a INTEGER NOT NULL REFERENCES faces(id) ON DELETE CASCADE,
		b INTEGER NOT NULL REFERENCES faces(id) ON DELETE CASCADE,
		PRIMARY KEY (a,b), CHECK (a<b))`); err != nil {
		return err
	}
	return tx.Commit()
}
