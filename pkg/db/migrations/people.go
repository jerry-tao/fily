package migrations

import "database/sql"

func init() { AddMigrations(2, migratePeople) }

func migratePeople(database *sql.DB) error {
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Migrations are recorded after Apply returns. A restart between those two commits is safe.
	var applied bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='face_scans')").Scan(&applied); err != nil {
		return err
	}
	if applied {
		return nil
	}
	// Preserve the existing photo cleanup trigger across the recognition-table rebuild.
	var cleanup string
	if err = tx.QueryRow("SELECT sql FROM sqlite_master WHERE type='trigger' AND name='delete_photo_references'").Scan(&cleanup); err != nil {
		return err
	}
	if _, err = tx.Exec(`
 DROP TRIGGER delete_photo_references;
 CREATE TABLE recognition_new(
  id INTEGER PRIMARY KEY AUTOINCREMENT, face_id INTEGER REFERENCES faces(id) ON DELETE SET NULL,
  photo_id INTEGER NOT NULL REFERENCES photos(id) ON DELETE CASCADE,
  top INTEGER, right INTEGER, bottom INTEGER, left INTEGER);
 INSERT INTO recognition_new SELECT r.id,f.id,r.photo_id,r.top,r.right,r.bottom,r.left FROM face_recognition r
 LEFT JOIN faces f ON f.id=r.face_id JOIN photos p ON p.id=r.photo_id;
 UPDATE faces SET name='' WHERE lower(name)='unknown';
 DROP TABLE face_recognition;
 ALTER TABLE recognition_new RENAME TO face_recognition;
 CREATE INDEX idx_face_photo ON face_recognition(face_id,photo_id);
 CREATE INDEX idx_recognition_photo ON face_recognition(photo_id);
 CREATE TABLE face_scans(photo_id INTEGER PRIMARY KEY REFERENCES photos(id) ON DELETE CASCADE,
  checksum BLOB, content_hash BLOB, model TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 1, updated INTEGER NOT NULL DEFAULT (unixepoch()));
 CREATE TABLE face_features(id INTEGER PRIMARY KEY REFERENCES face_recognition(id) ON DELETE CASCADE,
  model TEXT NOT NULL, vector BLOB, score REAL NOT NULL, avatar BLOB,
  eligible INTEGER NOT NULL DEFAULT 0, needs_group INTEGER NOT NULL DEFAULT 0, locked INTEGER NOT NULL DEFAULT 0, review INTEGER NOT NULL DEFAULT 0);
 CREATE TABLE face_exclusions(sample_id INTEGER NOT NULL REFERENCES face_recognition(id) ON DELETE CASCADE,
  person_id INTEGER NOT NULL REFERENCES faces(id) ON DELETE CASCADE, PRIMARY KEY(sample_id,person_id));
 CREATE INDEX idx_features_model ON face_features(model);
 CREATE INDEX idx_face_group_queue ON face_features(id) WHERE needs_group=1;
 CREATE TRIGGER invalidate_changed_faces AFTER UPDATE OF checksum ON photos
 WHEN NEW.checksum IS NOT OLD.checksum BEGIN
  DELETE FROM face_scans WHERE photo_id=NEW.id;
  DELETE FROM face_detected WHERE photo_id=NEW.id;
  DELETE FROM face_recognition WHERE photo_id=NEW.id;
 END;
 `); err != nil {
		return err
	}
	if _, err = tx.Exec(cleanup); err != nil {
		return err
	}
	return tx.Commit()
}
