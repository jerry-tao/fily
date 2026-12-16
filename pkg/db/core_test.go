package db

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuckets(t *testing.T) {
	database := initTestDatabase(t)
	defer database.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	err := database.CreateBucket(bucket)
	assert.NoError(t, err)
	assert.NotEqual(t, 0, bucket.ID)

	byName, err := database.GetBucketByName("test_bucket")
	assert.NoError(t, err)
	assert.Equal(t, bucket.ID, byName.ID)

	byID, err := database.GetBucket(bucket.ID)
	assert.NoError(t, err)
	assert.Equal(t, bucket.Name, byID.Name)

	buckets, err := database.ListBucket()
	assert.NoError(t, err)
	assert.Equal(t, 1, len(buckets))
	assert.Equal(t, bucket.ID, buckets[0].ID)

	bucket.Name = "test_bucket2"
	err = database.UpdateBucket(bucket)
	assert.NoError(t, err)

	err = database.DeleteBucket(bucket.ID)
	assert.NoError(t, err)
}

func TestCreateFileSuccessfully(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	err := db.CreateBucket(&Bucket{Name: "test_bucket", Location: "testdata"})
	assert.NotEqual(t, 0, err)
	file := &File{BucketID: 1, Name: "testfile.txt", Path: "/testfile.txt", Directory: "/", Size: 1234}
	err = db.CreateFile(file)
	assert.NoError(t, err)
	assert.NotEqual(t, 0, file.ID)

	err = db.CreateFile(&File{BucketID: 1})
	// TODO this error is hard to wrap
	//CHECK constraint failed: name <> ''
	assert.NotNil(t, err)
}

func TestGetFileByIDSuccessfully(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	assert.NoError(t, db.CreateBucket(&Bucket{Name: "test_bucket", Location: "testdata"}))
	file := &File{BucketID: 1, Name: "testfile.txt", Directory: "/", Path: "testfile.txt", Size: 1234}
	assert.NoError(t, db.CreateFile(file))
	retrievedFile, err := db.GetFileByID(file.ID)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	if retrievedFile.Path != file.Path {
		t.Errorf("expected file path %s, got %s", file.Path, retrievedFile.Path)
	}
}

func TestGetFileByPathSuccessfully(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	assert.NoError(t, db.CreateBucket(&Bucket{Name: "test_bucket", Location: "testdata"}))
	file := &File{BucketID: 1, Directory: "/", Name: "testfile.txt", Path: "/testfile.txt", Size: 1234}
	assert.NoError(t, db.CreateFile(file))
	retrievedFile, err := db.GetFile(1, "/testfile.txt")
	assert.NoError(t, err)
	assert.Equal(t, file.Path, retrievedFile.Path)
}

func TestGetFileByIDHandlesError(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	_, err := db.GetFileByID(999) // Non-existent ID
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestUpdateFileSuccessfully(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	assert.NoError(t, db.CreateBucket(&Bucket{Name: "test_bucket", Location: "testdata"}))
	file := &File{BucketID: 1, Directory: "/", Name: "testfile.txt", Path: "testfile.txt", Size: 1234}
	assert.NoError(t, db.CreateFile(file))
	file.Path = "updatedfile.txt"
	err := db.UpdateFile(file)
	assert.NoError(t, err)
	updatedFile, err := db.GetFileByID(file.ID)
	assert.NoError(t, err)
	assert.Equal(t, "updatedfile.txt", updatedFile.Path)
}

func TestDeleteFileSuccessfully(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	file := &File{BucketID: 1, Path: "testfile.txt", Size: 1234}
	db.CreateFile(file)
	// TODO delete a non existent file won't return error
	err := db.DeleteFile(file.ID)
	if err != nil {
		t.Errorf("expected no error, got %v", err)
	}
	_, err = db.GetFileByID(file.ID)
	if err == nil {
		t.Error("expected error, got nil")
	}
}

func TestListFileReturnsFilesInDirectory(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file1 := &File{BucketID: bucket.ID, Name: "file1.txt", Path: "dir/file1.txt", Directory: "dir", Size: 1234, IsDir: false}
	file2 := &File{BucketID: bucket.ID, Name: "file1.txt", Path: "dir/file2.txt", Directory: "dir", Size: 5678, IsDir: false}
	assert.NoError(t, db.CreateFile(file1))
	assert.NoError(t, db.CreateFile(file2))

	files, count, err := db.ListFile(bucket.ID, "dir", "", 0, 0)
	assert.NoError(t, err)
	assert.Equal(t, int64(2), count)
	assert.Equal(t, 2, len(files))

}

func TestListFileReturnsFilesWithPrefix(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file1 := &File{BucketID: bucket.ID, Directory: "/", Name: "file1.txt", Path: "prefix/file1.txt", Size: 1234, IsDir: false}
	file2 := &File{BucketID: bucket.ID, Directory: "/", Name: "file2.txt", Path: "prefix/file2.txt", Size: 5678, IsDir: false}
	assert.NoError(t, db.CreateFile(file1))
	assert.NoError(t, db.CreateFile(file2))

	files, count, err := db.ListFile(bucket.ID, "", "prefix", 0, 0)
	assert.NoError(t, err)
	assert.Equal(t, int64(2), count)
	assert.Equal(t, 2, len(files))
}

func TestListFileHandlesEmptyResult(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket"}
	db.CreateBucket(bucket)
	files, count, err := db.ListFile(bucket.ID, "nonexistent", "", 0, 0)
	assert.NoError(t, err)
	assert.Equal(t, int64(0), count)
	assert.Equal(t, 0, len(files))
}

func TestListFileHandlesPagination(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	for i := 1; i <= 10; i++ {
		file := &File{BucketID: bucket.ID, Directory: "/", Name: fmt.Sprintf("file%d.txt", i), Path: fmt.Sprintf("file%d.txt", i), Size: int64(i * 100), IsDir: false}
		assert.NoError(t, db.CreateFile(file))
	}
	files, count, err := db.ListFile(bucket.ID, "", "", 0, 5)
	assert.NoError(t, err)
	assert.Equal(t, int64(10), count)
	assert.Equal(t, 5, len(files))
}

func TestListFileComputesRecursiveDirSize(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))

	entries := []*File{
		{BucketID: bucket.ID, Directory: "/", Name: "/", Path: "/", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/", Name: "folder", Path: "/folder", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/folder", Name: "sub", Path: "/folder/sub", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/folder", Name: "a.bin", Path: "/folder/a.bin", Size: 120, IsDir: false},
		{BucketID: bucket.ID, Directory: "/folder/sub", Name: "b.bin", Path: "/folder/sub/b.bin", Size: 380, IsDir: false},
		{BucketID: bucket.ID, Directory: "/", Name: "folder2", Path: "/folder2", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/folder2", Name: "c.bin", Path: "/folder2/c.bin", Size: 9999, IsDir: false},
		{BucketID: bucket.ID, Directory: "/", Name: "empty", Path: "/empty", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/empty", Name: "nested", Path: "/empty/nested", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/", Name: "100%_dir", Path: "/100%_dir", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/100%_dir", Name: "x.bin", Path: "/100%_dir/x.bin", Size: 300, IsDir: false},
		{BucketID: bucket.ID, Directory: "/", Name: "1000_dir", Path: "/1000_dir", Size: 4096, IsDir: true},
		{BucketID: bucket.ID, Directory: "/1000_dir", Name: "y.bin", Path: "/1000_dir/y.bin", Size: 700, IsDir: false},
		{BucketID: bucket.ID, Directory: "/", Name: "root.bin", Path: "/root.bin", Size: 42, IsDir: false},
	}
	for _, entry := range entries {
		assert.NoError(t, db.CreateFile(entry))
	}

	files, count, err := db.ListFile(bucket.ID, "/", "", 0, 0)
	assert.NoError(t, err)
	assert.Equal(t, int64(6), count)

	sizes := make(map[string]int64, len(files))
	for _, file := range files {
		sizes[file.Path] = file.Size
	}
	assert.Equal(t, map[string]int64{
		"/folder":   500,
		"/folder2":  9999,
		"/empty":    0,
		"/100%_dir": 300,
		"/1000_dir": 700,
		"/root.bin": 42,
	}, sizes)
}

func TestSearchFileReturnsMatchingFiles(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file1 := &File{BucketID: bucket.ID, Directory: "/", Name: "file1.txt", Path: "file1.txt", Size: 1234, IsDir: false}
	file2 := &File{BucketID: bucket.ID, Directory: "/", Name: "file2.txt", Path: "file2.txt", Size: 5678, IsDir: false}
	assert.NoError(t, db.CreateFile(file1))
	assert.NoError(t, db.CreateFile(file2))
	files, err := db.SearchFile("file", "")
	assert.NoError(t, err)
	assert.Equal(t, 2, len(files))
}

func TestSearchFileReturnsFilesWithExtension(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file1 := &File{BucketID: bucket.ID, Directory: "/", Name: "file1.txt", Path: "file1.txt", Size: 1234, IsDir: false, Ext: ".txt"}
	file2 := &File{BucketID: bucket.ID, Directory: "/", Name: "file2.log", Path: "file2.log", Size: 5678, IsDir: false, Ext: ".log"}
	assert.NoError(t, db.CreateFile(file1))
	assert.NoError(t, db.CreateFile(file2))

	files, err := db.SearchFile("file", ".txt")
	assert.NoError(t, err)
	assert.Equal(t, 1, len(files))
	assert.Equal(t, ".txt", files[0].Ext)
}

func TestSearchFileHandlesNoMatches(t *testing.T) {
	db := initTestDatabase(t)
	defer db.Close()
	bucket := &Bucket{Name: "test_bucket", Location: "testdata"}
	assert.NoError(t, db.CreateBucket(bucket))
	file := &File{
		BucketID:  bucket.ID,
		Name:      "file1.txt",
		Path:      "/file1.txt",
		Directory: "/",
		Size:      1234,
		IsDir:     false}
	assert.NoError(t, db.CreateFile(file))
	files, err := db.SearchFile("nonexistent", "")
	assert.NoError(t, err)
	assert.Equal(t, 0, len(files))
}
