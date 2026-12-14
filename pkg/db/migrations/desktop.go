package migrations

import "database/sql"

func init() {
	AddMigrations(2026121401, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS desktop_listener (
			id INTEGER PRIMARY KEY CHECK (id = 1),
			address TEXT NOT NULL
		)`)
		return err
	})
}
