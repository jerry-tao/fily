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
	AddMigrations(2026121402, func(db *sql.DB) error {
		// Replace the original trigger on existing installations too. Report
		// tables cascade when a notification falls out of the retained window.
		_, err := db.Exec(`DROP TRIGGER IF EXISTS trim_notifications;
		CREATE TRIGGER trim_notifications AFTER INSERT ON notifications
		BEGIN
			DELETE FROM notifications WHERE id <= (
				SELECT id FROM notifications ORDER BY id DESC LIMIT 1 OFFSET 200
			);
		END;
		CREATE TABLE IF NOT EXISTS task_runs (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			started_at DATETIME NOT NULL,
			finished_at DATETIME NOT NULL,
			status TEXT NOT NULL,
			summary TEXT NOT NULL
		);
		CREATE TRIGGER IF NOT EXISTS trim_task_runs AFTER INSERT ON task_runs
		BEGIN
			DELETE FROM task_runs WHERE id <= (
				SELECT id FROM task_runs ORDER BY id DESC LIMIT 1 OFFSET 200
			);
		END;`)
		return err
	})
}
