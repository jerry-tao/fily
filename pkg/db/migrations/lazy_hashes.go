package migrations

import "database/sql"

func init() { AddMigrations(11, migrateLazyHashes) }

func migrateLazyHashes(database *sql.DB) error {
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var applied bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('photos') WHERE name='source_mod_time')").Scan(&applied); err != nil {
		return err
	}
	if applied {
		return tx.Commit()
	}
	_, err = tx.Exec(`
		CREATE INDEX idx_files_candidate_size ON files(size) WHERE is_dir=0;
		CREATE TABLE file_samples(file_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE, sample BLOB NOT NULL);
		CREATE TRIGGER invalidate_file_sample AFTER UPDATE OF size,mod_time,mod ON files BEGIN
			DELETE FROM file_samples WHERE file_id=NEW.id;
		END;
		ALTER TABLE photos ADD COLUMN source_size INTEGER;
		ALTER TABLE photos ADD COLUMN source_mod_time DATETIME;
		DROP TRIGGER invalidate_changed_faces;
		CREATE TRIGGER preserve_verified_faces AFTER UPDATE OF checksum ON photos
		WHEN coalesce(length(OLD.checksum),0)=0 AND length(NEW.checksum)>0
		BEGIN
			UPDATE face_scans SET checksum=NEW.checksum WHERE photo_id=NEW.id AND content_hash=NEW.checksum;
		END;
		CREATE TRIGGER invalidate_changed_faces AFTER UPDATE OF checksum,source_size,source_mod_time ON photos
		WHEN (NEW.checksum IS NOT OLD.checksum AND NOT EXISTS(
			SELECT 1 FROM face_scans WHERE photo_id=NEW.id AND coalesce(length(OLD.checksum),0)=0 AND content_hash=NEW.checksum
		)) OR (coalesce(length(NEW.checksum),0)=0 AND coalesce(length(OLD.checksum),0)=0 AND
			(NEW.source_size IS NOT OLD.source_size OR NEW.source_mod_time IS NOT OLD.source_mod_time))
		BEGIN
			DELETE FROM face_scans WHERE photo_id=NEW.id;
			DELETE FROM face_detected WHERE photo_id=NEW.id;
			DELETE FROM face_recognition WHERE photo_id=NEW.id;
		END;`)
	if err != nil {
		return err
	}
	return tx.Commit()
}
