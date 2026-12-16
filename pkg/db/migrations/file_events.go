package migrations

import "database/sql"

func init() { AddMigrations(2026121602, migrateFileEvents) }

func migrateFileEvents(db *sql.DB) error {
	_, err := db.Exec(`CREATE TABLE IF NOT EXISTS file_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		occurred_at INTEGER NOT NULL,
		type TEXT NOT NULL CHECK(type IN ('created', 'modified', 'deleted', 'moved')),
		source TEXT NOT NULL,
		bucket_id INTEGER NOT NULL,
		bucket TEXT NOT NULL,
		path TEXT NOT NULL,
		from_bucket_id INTEGER NOT NULL DEFAULT 0,
		from_bucket TEXT NOT NULL DEFAULT '',
		from_path TEXT NOT NULL DEFAULT '',
		is_dir INTEGER NOT NULL DEFAULT 0,
		size INTEGER NOT NULL DEFAULT 0,
		mod_time INTEGER,
		checksum TEXT NOT NULL DEFAULT ''
	);
	CREATE INDEX IF NOT EXISTS idx_file_events_bucket_id ON file_events(bucket_id, id);
	CREATE INDEX IF NOT EXISTS idx_file_events_from_bucket_id ON file_events(from_bucket_id, id) WHERE from_bucket_id > 0;
	CREATE INDEX IF NOT EXISTS idx_file_events_type_id ON file_events(type, id);
	CREATE INDEX IF NOT EXISTS idx_file_events_occurred_at ON file_events(occurred_at);
	CREATE TABLE IF NOT EXISTS file_event_meta (
		id INTEGER PRIMARY KEY CHECK(id = 1),
		pruned_through INTEGER NOT NULL DEFAULT 0
	);
	INSERT OR IGNORE INTO file_event_meta(id, pruned_through) VALUES (1, 0);`)
	return err
}
