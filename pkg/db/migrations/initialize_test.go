package migrations

import (
	"database/sql"
	"testing"

	_ "github.com/mattn/go-sqlite3"
)

func TestMigrate0CreatesBucketsTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM buckets LIMIT 1")
	if err != nil {
		t.Fatalf("Buckets table not created: %v", err)
	}
}

func TestMigrate0CreatesFilesTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM files LIMIT 1")
	if err != nil {
		t.Fatalf("Files table not created: %v", err)
	}
}

func TestMigrate0CreatesPhotosTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM photos LIMIT 1")
	if err != nil {
		t.Fatalf("Photos table not created: %v", err)
	}
}

func TestMigrate0CreatesAlbumsTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM albums LIMIT 1")
	if err != nil {
		t.Fatalf("Albums table not created: %v", err)
	}
}

func TestMigrate0CreatesAlbumPhotoTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM album_photo LIMIT 1")
	if err != nil {
		t.Fatalf("AlbumPhoto table not created: %v", err)
	}
}

func TestMigrate0CreatesFacesTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM faces LIMIT 1")
	if err != nil {
		t.Fatalf("Faces table not created: %v", err)
	}
}

func TestMigrate0CreatesFaceRecognitionTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM face_recognition LIMIT 1")
	if err != nil {
		t.Fatalf("FaceRecognition table not created: %v", err)
	}
}

func TestMigrate0CreatesFaceDetectedTable(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM face_detected LIMIT 1")
	if err != nil {
		t.Fatalf("FaceDetected table not created: %v", err)
	}
}

func TestMigrate0CreatesIndexOnFaceRecognition(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	err = migrate0(db)
	if err != nil {
		t.Fatalf("Migration failed: %v", err)
	}

	_, err = db.Exec("SELECT 1 FROM sqlite_master WHERE type='index' AND name='idx_face_photo'")
	if err != nil {
		t.Fatalf("Index on FaceRecognition not created: %v", err)
	}
}
