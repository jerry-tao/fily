package fs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestRejectBucketRootDeletion(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()
	b := &db.Bucket{Name: "review", Location: filepath.Join(t.TempDir(), "bucket")}
	require.NoError(t, os.Mkdir(b.Location, 0700))
	b.MarkerID, err = BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(b))
	filename := filepath.Join(b.Location, "one")
	require.NoError(t, os.WriteFile(filename, []byte("example"), 0600))
	f := NewFS(database)
	require.NoError(t, f.IndexBucket(b.Name))
	for _, name := range []string{"/review", "/review/", "/review/.", "/review/one/.."} {
		require.Error(t, f.RemoveAll(name))
		require.FileExists(t, filename)
		require.NoError(t, CheckBucketMarker(b.Location, b.MarkerID))
	}
}

func TestExclusiveUploadRechecksOnClose(t *testing.T) {
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	defer database.Close()
	b := &db.Bucket{Name: "docs", Location: t.TempDir()}
	b.MarkerID, err = BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(b))
	f := NewFS(database)
	open := func(value string) File {
		file, err := f.OpenFile("/docs/new", os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		require.NoError(t, err)
		_, err = file.Write([]byte(value))
		require.NoError(t, err)
		return file
	}
	first, second := open("original"), open("second")
	require.NoError(t, first.Close())
	require.ErrorIs(t, second.Close(), os.ErrExist)
	file, err := database.GetFile(b.ID, "/new")
	require.NoError(t, err)
	require.EqualValues(t, len("original"), file.Size)
	got, err := os.ReadFile(filepath.Join(b.Location, "new"))
	require.NoError(t, err)
	require.Equal(t, "original", string(got))
}
