package photos

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/require"
)

func TestScanRepairsMissingChecksums(t *testing.T) {
	for _, tc := range []struct {
		name string
		sum  []byte
	}{{"null", nil}, {"empty blob", []byte{}}} {
		t.Run(tc.name, func(t *testing.T) {
			database, err := db.Initialize(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, database.Close()) })
			bucket := &db.Bucket{Name: "photos", Location: t.TempDir()}
			bucket.MarkerID, err = fs.BindBucketMarker(bucket.Location, "")
			require.NoError(t, err)
			require.NoError(t, database.CreateBucket(bucket))

			var data bytes.Buffer
			require.NoError(t, png.Encode(&data, image.NewGray(image.Rect(0, 0, 7, 11))))
			filename := filepath.Join(bucket.Location, "sample.png")
			require.NoError(t, os.WriteFile(filename, data.Bytes(), 0600))
			info, err := os.Stat(filename)
			require.NoError(t, err)
			file := &db.File{BucketID: bucket.ID, Directory: "/", Path: "/sample.png", Name: "sample.png",
				Ext: ".png", Size: info.Size(), ModTime: info.ModTime(), Checksum: tc.sum}
			require.NoError(t, database.CreateFile(file))
			photo := &db.Photo{FileID: &file.ID, Checksum: tc.sum, Width: 1}
			require.NoError(t, database.CreatePhoto(photo))

			scanner := &Service{db: database}
			require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(bucket.ID))
			refreshed, err := database.GetPhotoByFileID(file.ID)
			require.NoError(t, err)
			require.Equal(t, 7, refreshed.Width)

			// A lazy index and another photo scan can reuse metadata without hashing the image.
			require.NoError(t, fs.NewFS(database).IndexBucket(bucket.Name))
			require.Equal(t, bucketScanResult{}, scanner.scanBucket(bucket.ID))
			// Enabling full hashing subsequently backfills the same row.
			require.NoError(t, fs.NewFSWithHashPolicy(database, func() bool { return true }).IndexBucket(bucket.Name))
			want, err := fs.Hash("xxh3", filename)
			require.NoError(t, err)
			indexed, err := database.GetFile(bucket.ID, file.Path)
			require.NoError(t, err)
			require.Equal(t, file.ID, indexed.ID)
			require.Equal(t, want, indexed.Checksum)
			require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(bucket.ID))
			refreshed, err = database.GetPhotoByFileID(file.ID)
			require.NoError(t, err)
			require.Equal(t, photo.ID, refreshed.ID)
			require.Equal(t, want, refreshed.Checksum)
			require.Equal(t, bucketScanResult{}, scanner.scanBucket(bucket.ID))
		})
	}
}

func TestScanSkipsUnsupportedFilesInSQL(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })

	bucket := &db.Bucket{Name: "mixed", Location: t.TempDir()}
	bucket.MarkerID, err = fs.BindBucketMarker(bucket.Location, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(bucket))

	var data bytes.Buffer
	require.NoError(t, png.Encode(&data, image.NewGray(image.Rect(0, 0, 12, 16))))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "photo.png"), data.Bytes(), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "photo.png.thumbnail.jpg"), data.Bytes(), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "notes.txt"), []byte("hello"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, "sidecar.xmp"), []byte("<xmp/>"), 0o600))
	require.NoError(t, fs.NewFS(database).IndexBucket(bucket.Name))

	scanner := &Service{db: database}
	require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(bucket.ID))
	require.Equal(t, bucketScanResult{}, scanner.scanBucket(bucket.ID))
}

func TestScanSamePathInTwoBuckets(t *testing.T) {
	root := t.TempDir()
	database, err := db.Initialize(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	scanner := &Service{db: database}

	addPNG := func(bucketName string, width, height int) (*db.Bucket, *db.File) {
		t.Helper()
		bucket := &db.Bucket{Name: bucketName, Location: t.TempDir()}
		bucket.MarkerID, err = fs.BindBucketMarker(bucket.Location, "")
		require.NoError(t, err)
		require.NoError(t, database.CreateBucket(bucket))
		var data bytes.Buffer
		require.NoError(t, png.Encode(&data, image.NewGray(image.Rect(0, 0, width, height))))
		sum := sha256.Sum256(data.Bytes())
		file := &db.File{BucketID: bucket.ID, Name: "IMG_1.PNG", Path: "/IMG_1.PNG", Directory: "/", Ext: ".png", Checksum: sum[:]}
		require.NoError(t, os.WriteFile(filepath.Join(bucket.Location, file.Name), data.Bytes(), 0600))
		require.NoError(t, database.CreateFile(file))
		return bucket, file
	}
	pending := func(bucket *db.Bucket, want int) {
		t.Helper()
		files, count, err := database.ListPhotoFile(bucket.ID, 0, 0)
		require.NoError(t, err)
		require.Len(t, files, want)
		require.EqualValues(t, want, count)
		for _, file := range files {
			require.Equal(t, bucket.ID, file.BucketID)
		}
	}

	original, first := addPNG("Photos", 75, 162)
	require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(original.ID))
	trial, second := addPNG("PhotoSync-Test", 37, 80)
	pending(original, 0)
	pending(trial, 1)
	require.Error(t, scanner.scanFile(original, second))
	require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(trial.ID))

	// Restore the previous schema and the stale dimensions that could be
	// stored with a valid checksum. Reopening must queue both copies for repair.
	saved, err := database.GetPhotoByFileID(second.ID)
	require.NoError(t, err)
	require.Equal(t, 37, saved.Width)
	require.NoError(t, database.Close())
	legacy, err := sql.Open("sqlite3", filepath.Join(root, "fily.db"))
	require.NoError(t, err)
	_, err = legacy.Exec(`ALTER TABLE photos DROP COLUMN needs_metadata_scan;
		DELETE FROM migrations WHERE timestamp=7;
		UPDATE photos SET width=75, height=162 WHERE id=?`, saved.ID)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())
	database, err = db.Initialize(root)
	require.NoError(t, err)
	scanner.db = database
	pending(original, 1)
	pending(trial, 1)

	trialPath := filepath.Join(trial.Location, second.Name)
	require.NoError(t, os.Rename(trialPath, trialPath+".offline"))
	scanner.buckets = []int{trial.ID}
	require.NoError(t, scanner.ScanAll())
	notices, err := database.RecentNotifications()
	require.NoError(t, err)
	require.Len(t, notices, 1)
	require.Equal(t, "照片索引有错误", notices[0].Title)
	require.Contains(t, notices[0].Content, "文件失败 1 个")
	runs, err := database.RecentTaskRuns()
	require.NoError(t, err)
	require.Len(t, runs, 1)
	require.Equal(t, "indexPhoto", runs[0].Name)
	require.Equal(t, db.TaskWarning, runs[0].Status)
	require.Equal(t, notices[0].Content, runs[0].Summary)
	issues, err := database.NotificationDetails(notices[0].ID)
	require.NoError(t, err)
	require.Len(t, issues, 1)
	require.Equal(t, trial.Name, issues[0].Bucket)
	require.Equal(t, second.Path, issues[0].Path)
	require.NotEmpty(t, issues[0].Reason)
	pending(trial, 1)
	require.NoError(t, os.Rename(trialPath+".offline", trialPath))
	require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(trial.ID))
	pending(trial, 0)
	pending(original, 1)
	require.Equal(t, bucketScanResult{checked: 1}, scanner.scanBucket(original.ID))
	pending(original, 0)

	reader := database.PhotosInBuckets([]int{original.ID, trial.ID})
	photos, total, err := reader.ListPhotos(0, 0, "", nil, db.PhotoTypeAll, nil, 0, 0)
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Len(t, photos, 2)
	for _, photo := range photos {
		require.Equal(t, first.Path, photo.FilePath)
		if *photo.FileID == first.ID {
			require.Equal(t, original.ID, photo.BucketID)
			require.Equal(t, original.Name, photo.BucketName)
			require.Equal(t, [2]int{75, 162}, [2]int{photo.Width, photo.Height})
		} else {
			require.Equal(t, saved.ID, photo.ID)
			require.Equal(t, trial.ID, photo.BucketID)
			require.Equal(t, trial.Name, photo.BucketName)
			require.Equal(t, [2]int{37, 80}, [2]int{photo.Width, photo.Height})
		}
	}
}
