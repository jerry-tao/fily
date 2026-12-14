package fs

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/stretchr/testify/require"
)

// The same test runs without any notifications and through the partial index.
func TestIndexDefersActiveCopy(t *testing.T) {
	for _, partial := range []bool{false, true} {
		t.Run(map[bool]string{false: "scheduled", true: "events"}[partial], func(t *testing.T) {
			store, err := db.Initialize(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			b := db.Bucket{Name: "work", Location: t.TempDir()}
			b.MarkerID, err = BindBucketMarker(b.Location, "")
			require.NoError(t, err)
			require.NoError(t, store.CreateBucket(&b))
			path := filepath.Join(b.Location, "copy.bin")
			if partial {
				require.NoError(t, os.WriteFile(path, []byte("old"), 0600))
				require.NoError(t, NewFS(store).IndexBucket(b.Name))
			}
			f, err := os.Create(path)
			require.NoError(t, err)
			stop := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				for {
					if _, err := f.Write([]byte("copying")); err != nil {
						done <- err
						return
					}
					select {
					case <-stop:
						done <- f.Close()
						return
					case <-time.After(25 * time.Millisecond):
					}
				}
			}()
			index := NewFS(store)
			events := captureAudit(t)
			if partial {
				indexed, retry, err := IndexBucketPaths(store, &b, PathChanges{"copy.bin": false}, false)
				close(stop)
				require.NoError(t, <-done)
				require.NoError(t, err)
				require.Empty(t, indexed)
				require.Equal(t, []string{"/copy.bin"}, retry)
			} else {
				err = index.IndexBucket(b.Name)
				close(stop)
				require.NoError(t, <-done)
				require.ErrorIs(t, err, ErrFileChanging)
			}
			log := events()
			require.Len(t, log, 3)
			require.Equal(t, "/copy.bin", log[1].Path)
			require.Equal(t, "deferred", log[1].Status)
			require.Equal(t, "deferred", log[2].Status)
			require.Equal(t, 1, log[2].Counts.Deferred)
			previous, err := store.GetFile(b.ID, "/copy.bin")
			if partial {
				require.NoError(t, err)
				require.EqualValues(t, 3, previous.Size)
			} else {
				require.ErrorIs(t, err, sql.ErrNoRows)
			}
			require.NoError(t, index.IndexBucket(b.Name))
			row, err := store.GetFile(b.ID, "/copy.bin")
			require.NoError(t, err)
			info, err := os.Stat(path)
			require.NoError(t, err)
			require.Equal(t, info.Size(), row.Size)
		})
	}
}

func TestIndexEventRevalidatesCachedChecksum(t *testing.T) {
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	b := db.Bucket{Name: "docs", Location: t.TempDir()}
	b.MarkerID, err = BindBucketMarker(b.Location, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(&b))
	filename := filepath.Join(b.Location, "same_size")
	require.NoError(t, os.WriteFile(filename, []byte("old"), 0600))
	require.NoError(t, NewFSWithHashPolicy(store, func() bool { return true }).IndexBucket(b.Name))
	old, err := store.GetFile(b.ID, "/same_size")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filename, []byte("new"), 0600))
	require.NoError(t, os.Chtimes(filename, old.ModTime, old.ModTime))
	_, _, err = IndexBucketPaths(store, &b, PathChanges{"same_size": false}, false)
	require.NoError(t, err)
	updated, err := store.GetFile(b.ID, "/same_size")
	require.NoError(t, err)
	require.NotEqual(t, old.Checksum, updated.Checksum)
}
