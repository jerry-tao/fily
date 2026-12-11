package migrations

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMigratePhotoCleanupRepairsOldOrphans(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, migrate0(db))
	// Old pools could leave either a NULL file ID or a reference to a deleted file.
	_, err = db.Exec(`
		INSERT INTO photos (id, file_id, video, live) VALUES (1, NULL, 0, 0), (2, 99, 0, 0);
		INSERT INTO albums (id, name, cover_id) VALUES (1, 'family', 2);
		INSERT INTO faces (id, name, cover_id) VALUES (1, 'person', 2);
		INSERT INTO album_photo (album_id, photo_id) VALUES (1, 2);
		INSERT INTO face_detected (photo_id) VALUES (1), (3);
		INSERT INTO face_recognition (face_id, photo_id) VALUES (1, 2);
		PRAGMA foreign_keys = ON;
	`)
	require.NoError(t, err)
	require.NoError(t, migratePhotoCleanup(db))
	for _, table := range []string{"photos", "album_photo", "face_detected", "face_recognition"} {
		var count int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM "+table).Scan(&count))
		require.Zero(t, count, table)
	}
}
