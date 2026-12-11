package migrations

import "database/sql"

func init() {
	AddMigrations(1, migratePhotoCleanup)
}

func migratePhotoCleanup(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Run before the old file foreign key can set photos.file_id to NULL.
	_, err = tx.Exec(`
		CREATE INDEX IF NOT EXISTS idx_album_photo_photo ON album_photo(photo_id);
		CREATE INDEX IF NOT EXISTS idx_recognition_photo ON face_recognition(photo_id);
		CREATE INDEX IF NOT EXISTS idx_album_cover ON albums(cover_id);
		CREATE INDEX IF NOT EXISTS idx_face_cover ON faces(cover_id);

		CREATE TRIGGER IF NOT EXISTS delete_file_photos BEFORE DELETE ON files
		BEGIN
			DELETE FROM photos WHERE file_id = OLD.id;
		END;
		CREATE TRIGGER IF NOT EXISTS delete_photo_references BEFORE DELETE ON photos
		BEGIN
			DELETE FROM album_photo WHERE photo_id = OLD.id;
			DELETE FROM face_recognition WHERE photo_id = OLD.id;
			DELETE FROM face_detected WHERE photo_id = OLD.id;
			UPDATE albums SET cover_id = 0 WHERE cover_id = OLD.id;
			UPDATE faces SET cover_id = 0 WHERE cover_id = OLD.id;
		END;

		DELETE FROM photos WHERE NOT EXISTS (
			SELECT 1 FROM files JOIN buckets ON buckets.id = files.bucket_id
			WHERE files.id = photos.file_id
		);
		DELETE FROM album_photo WHERE photo_id NOT IN (SELECT id FROM photos);
		DELETE FROM face_recognition WHERE photo_id NOT IN (SELECT id FROM photos);
		DELETE FROM face_detected WHERE photo_id NOT IN (SELECT id FROM photos);
		UPDATE albums SET cover_id = 0 WHERE cover_id NOT IN (SELECT id FROM photos) AND cover_id <> 0;
		UPDATE faces SET cover_id = 0 WHERE cover_id NOT IN (SELECT id FROM photos) AND cover_id <> 0;
	`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
