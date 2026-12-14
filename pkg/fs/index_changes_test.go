package fs

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

func TestFullIndexReportsPublishedChanges(t *testing.T) {
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	b := db.Bucket{Name: "library", Location: t.TempDir()}
	b.MarkerID, err = BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(&b))
	hashAll := false
	files := NewFSWithHashPolicy(store, func() bool { return hashAll })
	check := func(want PathChanges) {
		t.Helper()
		changes, err := files.IndexBucketChanges(b.Name)
		require.NoError(t, err)
		require.Equal(t, IndexChanges{Paths: want}, changes)
	}
	check(nil)
	dir := filepath.Join(b.Location, "album")
	require.NoError(t, os.Mkdir(dir, 0700))
	file := filepath.Join(dir, "track.mp3")
	require.NoError(t, os.WriteFile(file, []byte("v1"), 0600))
	check(PathChanges{"album": false, "album/track.mp3": false})
	check(nil)
	hashAll = true
	check(nil) // Backfilling a missing checksum is not a media edit.
	require.NoError(t, os.WriteFile(file, []byte("longer"), 0600))
	check(PathChanges{"album/track.mp3": false})
	require.NoError(t, os.Rename(file, file+".lrc"))
	check(PathChanges{"album/track.mp3": true, "album/track.mp3.lrc": false})
	require.NoError(t, os.RemoveAll(dir))
	check(PathChanges{"album": true, "album/track.mp3.lrc": true})
	check(nil)
}

func TestIndexChangesBoundLargeImports(t *testing.T) {
	var changes IndexChanges
	for i := range 1000 {
		changes.record(fmt.Sprintf("/%d", i), nil, &db.File{})
	}
	require.True(t, changes.Full)
	require.Nil(t, changes.Paths)
}
