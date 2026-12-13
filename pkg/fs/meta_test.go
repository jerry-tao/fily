package fs

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIndexRetriesFailedHash(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, "sample.txt")
	missingTarget := filepath.Join(t.TempDir(), "missing")
	if err := os.Symlink(missingTarget, name); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	database, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	bucket := &db.Bucket{Name: "test", Location: root}
	bucket.MarkerID, err = BindBucketMarker(root, "")
	require.NoError(t, err)
	require.NoError(t, database.CreateBucket(bucket))
	index := NewFSWithHashPolicy(database, func() bool { return true })
	require.NoError(t, os.WriteFile(filepath.Join(root, "valid.txt"), nil, 0600))

	err = index.IndexBucket(bucket.Name)
	require.ErrorIs(t, err, IndexFailures(1))
	var issues IndexIssues
	require.ErrorAs(t, err, &issues)
	require.Len(t, issues, 1)
	require.Equal(t, "/sample.txt", issues[0].Path)
	require.NotEmpty(t, issues[0].Reason)
	_, err = database.GetFile(bucket.ID, "/sample.txt")
	require.ErrorIs(t, err, sql.ErrNoRows)
	emptyFile, err := database.GetFile(bucket.ID, "/valid.txt")
	require.NoError(t, err)
	require.NotEmpty(t, emptyFile.Checksum)

	require.NoError(t, os.Remove(name))
	require.NoError(t, os.WriteFile(name, []byte("first"), 0600))
	require.NoError(t, index.IndexBucket(bucket.Name))
	first, err := database.GetFile(bucket.ID, "/sample.txt")
	require.NoError(t, err)
	require.NotEmpty(t, first.Checksum)

	require.NoError(t, os.Remove(name))
	require.NoError(t, os.Symlink(missingTarget, name))
	require.ErrorIs(t, index.IndexBucket(bucket.Name), IndexFailures(1))
	afterFailure, err := database.GetFile(bucket.ID, "/sample.txt")
	require.NoError(t, err)
	require.Equal(t, first, afterFailure)

	require.NoError(t, os.Remove(name))
	require.NoError(t, os.WriteFile(name, []byte("recovered"), 0600))
	require.NoError(t, index.IndexBucket(bucket.Name))
	recovered, err := database.GetFile(bucket.ID, "/sample.txt")
	require.NoError(t, err)
	want, err := Hash("xxh3", name)
	require.NoError(t, err)
	require.Equal(t, first.ID, recovered.ID)
	require.Equal(t, want, recovered.Checksum)
	require.EqualValues(t, len("recovered"), recovered.Size)
}

func TestDBF(t *testing.T) {
	tf, _ := newTestFS(t)
	file, err := tf.Create("/test/read.txt")
	assert.NoError(t, err)
	file.Write([]byte("hello world"))
	file.Close()

	file, err = tf.Open("/test/read.txt")
	assert.NoError(t, err)

	// TODO should have error
	dirs, err := file.Readdir(0)
	assert.NoError(t, err)
	assert.Equal(t, 0, len(dirs))

	info, err := file.Stat()
	assert.NoError(t, err)
	assert.Equal(t, "read.txt", info.Name())
	assert.Equal(t, int64(11), info.Size())
	// todo not same on windows
	//assert.Equal(t, os.FileMode(0o644), info.Mode())
	assert.False(t, info.IsDir())
	assert.Greater(t, info.ModTime().Unix(), int64(0))

	assert.Greater(t, len(file.Checksum()), 0)

}

func TestDBFDir(t *testing.T) {
	tf, _ := newTestFS(t)
	err := tf.MkdirAll("/test/dbfdir", os.ModePerm)
	assert.NoError(t, err)
	file, err := tf.Create("/test/dbfdir/read.txt")
	assert.NoError(t, err)
	file.Write([]byte("hello world"))
	file.Close()

	file, err = tf.Open("/test/dbfdir")
	assert.NoError(t, err)

	// TODO should have error
	// TODO why should have error?
	// TODO fail on windows
	//dirs, err := file.Readdir(0)
	//assert.NoError(t, err)
	//assert.Equal(t, 1, len(dirs))

	info, err := file.Stat()
	assert.NoError(t, err)
	assert.Equal(t, "dbfdir", info.Name())
	assert.True(t, info.IsDir())
	assert.Greater(t, info.ModTime().Unix(), int64(0))

}
