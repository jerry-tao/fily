package migrations

import (
	"database/sql"
)

// init registers the migration function for version 0.
func init() {
	AddMigrations(0, migrate0)
}

// ddls0 contains the SQL statements to create the necessary tables and indexes.
var ddls0 = []string{
	`CREATE TABLE IF NOT EXISTS buckets (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		name TEXT NOT NULL UNIQUE  CHECK(name <> ''),
    		location TEXT NOT NULL CHECK(location <> ''),
    		description TEXT,
    		backups TEXT
    		)`,
	`CREATE TABLE IF NOT EXISTS files (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		bucket_id INTEGER NOT NULL REFERENCES buckets(id), 
    		name TEXT NOT NULL CHECK(name <> ''),
    		checksum BLOB,
    		size INTEGER NOT NULL,
    		mod_time TIMESTAMP NOT NULL,
    		path TEXT NOT NULL CHECK(path <> ''),
    		directory TEXT NOT NULL CHECK(directory <> ''),
    		mod INTEGER NOT NULL,
			is_dir INTEGER NOT NULL,
    		ext TEXT NOT NULL,
        	UNIQUE (bucket_id, path))`,
	// TODO do we allow delete file without delete photo?
	`CREATE TABLE IF NOT EXISTS photos (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		file_id INTEGER UNIQUE DEFAULT NULL REFERENCES files(id) ON DELETE SET DEFAULT, 
    		checksum BLOB,
    		width INTEGER,
    		height INTEGER,
    		make TEXT,
    		model TEXT,
    		lens_make TEXT,
    		lens_model TEXT,
    		pixel_x_dimension INTEGER,
    		pixel_y_dimension INTEGER,
    		orientation INTEGER,
    		exposure_time_numerator INTEGER,
    		exposure_time_denominator INTEGER,
    		exposure_program TEXT,
    		time TIMESTAMP,
    		country TEXT,
    		country_long TEXT,
    		country_code_2 TEXT,
    		country_code_3 TEXT,
    		continent TEXT,
    		region TEXT,
    		sub_region TEXT,
    		province TEXT,
    		province_code TEXT,
    		city TEXT,
    		gps_info TEXT,
    		exif_tags TEXT, 
    		video INTEGER NOT NULL,
    		live INTEGER NOT NULL)`,
	`CREATE TABLE IF NOT EXISTS albums (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		name TEXT NOT NULL,
    		description TEXT,
    		cover_id INTEGER)`,
	`CREATE TABLE IF NOT EXISTS album_photo (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		album_id INTEGER NOT NULL REFERENCES albums(id),
    		photo_id INTEGER NOT NULL REFERENCES photos(id))`,
	`CREATE TABLE IF NOT EXISTS faces (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		tag TEXT,
    		cover_id INTEGER,
    		name TEXT)`,
	`CREATE TABLE IF NOT EXISTS face_recognition (
    		id INTEGER PRIMARY KEY AUTOINCREMENT,
    		face_id INTEGER NOT NULL REFERENCES faces(id),
    		photo_id INTEGER NOT NULL REFERENCES photos(id),
    		top INTEGER,
    		right INTEGER,
    		bottom INTEGER,
    		left INTEGER)`,
	`CREATE TABLE IF NOT EXISTS face_detected (photo_id INTEGER PRIMARY KEY REFERENCES photos(id))`,
	`CREATE INDEX IF NOT EXISTS idx_face_photo ON face_recognition(face_id, photo_id)`,
}

// migrate0 executes the SQL statements in ddls0 to create the necessary tables and indexes.
func migrate0(db *sql.DB) error {
	for _, ddl := range ddls0 {
		_, err := db.Exec(ddl)
		if err != nil {
			return err
		}
	}

	return nil
}
