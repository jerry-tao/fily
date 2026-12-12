package migrations

import "database/sql"

func init() {
	AddMigrations(9, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS notifications (
			id INTEGER PRIMARY KEY,
			title TEXT NOT NULL,
			content TEXT NOT NULL
		);
		CREATE TRIGGER IF NOT EXISTS trim_notifications AFTER INSERT ON notifications
		BEGIN
			DELETE FROM notifications WHERE id <= NEW.id - 20;
		END;`)
		return err
	})
	AddMigrations(2026121201, func(db *sql.DB) error {
		_, err := db.Exec(`CREATE TABLE IF NOT EXISTS notification_reports (
			notification_id INTEGER PRIMARY KEY REFERENCES notifications(id) ON DELETE CASCADE,
			created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
			detail_count INTEGER NOT NULL,
			details_json TEXT NOT NULL
		)`)
		return err
	})
}
