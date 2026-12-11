package fily

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/cron"
	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func startWatchedBucket(t *testing.T) (*Service, db.Database, db.Bucket) {
	t.Helper()
	cron.Init(t.TempDir())
	store, err := db.Initialize(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	root := t.TempDir()
	b := db.Bucket{Name: "media", Location: root}
	b.MarkerID, err = fs.BindBucketMarker(root, "")
	require.NoError(t, err)
	require.NoError(t, store.CreateBucket(&b))
	s := &Service{db: store, fs: fs.NewFS(store), buckets: make(map[int]*bucketWorker)}
	t.Cleanup(s.stopBucketJobs)
	s.bucketMu.Lock()
	err = s.configureBucket(&b, "")
	s.bucketMu.Unlock()
	require.NoError(t, err)
	require.Eventually(t, func() bool { v, err := store.RecentNotifications(); return err == nil && len(v) > 0 }, 5*time.Second, 20*time.Millisecond)

	return s, store, b
}

func TestWatchUpdatesOnlyChangedPaths(t *testing.T) {
	s, store, b := startWatchedBucket(t)
	root := b.Location
	var err error
	// An unrelated stale row is a witness that events never run a full index.
	require.NoError(t, store.CreateFile(&db.File{BucketID: b.ID, Name: "stale", Path: "/stale", Directory: "/"}))
	ready := func(name string, size int64) {
		t.Helper()
		require.Eventually(t, func() bool { f, err := store.GetFile(b.ID, name); return err == nil && f.Size == size }, 8*time.Second, 30*time.Millisecond, name)
	}
	gone := func(name string) {
		t.Helper()
		require.Eventually(t, func() bool { _, err := store.GetFile(b.ID, name); return errors.Is(err, sql.ErrNoRows) }, 5*time.Second, 30*time.Millisecond, name)
	}
	incoming := filepath.Join(t.TempDir(), "album")
	require.NoError(t, os.MkdirAll(filepath.Join(incoming, "raw"), 0700))
	require.NoError(t, os.WriteFile(filepath.Join(incoming, "raw", "sample.txt"), []byte("one"), 0600))
	dir := filepath.Join(root, "album")
	require.NoError(t, os.Rename(incoming, dir))
	ready("/album/raw/sample.txt", 3)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "raw", "sample.txt"), []byte("larger"), 0600))
	ready("/album/raw/sample.txt", 6)
	renamed := filepath.Join(root, "renamed")
	require.NoError(t, os.Rename(dir, renamed))
	gone("/album/raw/sample.txt")
	ready("/renamed/raw/sample.txt", 6)
	require.NoError(t, os.WriteFile(filepath.Join(renamed, "raw", "after.txt"), []byte("after"), 0600))
	ready("/renamed/raw/after.txt", 5)
	require.NoError(t, os.RemoveAll(renamed))
	gone("/renamed")
	gone("/renamed/raw/after.txt")
	_, err = store.GetFile(b.ID, "/stale")
	require.NoError(t, err)
	s.queueScheduledBuckets(true)
	gone("/stale")
}

// The bucket can disappear between notifications, for example when a portable
// disk is disconnected. Reattach the same identity and recover the event gap.
func TestWatchRecoversAfterDisconnect(t *testing.T) {
	_, store, b := startWatchedBucket(t)
	marker := filepath.Join(b.Location, fs.BucketMarkerName)
	away := filepath.Join(t.TempDir(), "marker")
	require.NoError(t, os.Rename(marker, away))
	require.Eventually(t, func() bool {
		n, err := store.RecentNotifications()
		return err == nil && len(n) > 0 && n[0].Title == "存储桶索引有错误"
	}, 5*time.Second, 20*time.Millisecond)
	file := filepath.Join(b.Location, "while-offline")
	require.NoError(t, os.WriteFile(file, []byte("gap"), 0600))
	require.NoError(t, os.Rename(away, marker))
	require.Eventually(t, func() bool { f, err := store.GetFile(b.ID, "/while-offline"); return err == nil && f.Size == 3 }, 40*time.Second, 100*time.Millisecond)
	require.NoError(t, os.WriteFile(file, []byte("after reconnect"), 0600))
	require.Eventually(t, func() bool { f, err := store.GetFile(b.ID, "/while-offline"); return err == nil && f.Size == 15 }, 5*time.Second, 30*time.Millisecond)
}

func TestScheduledBackupRetriesBusyFile(t *testing.T) {
	s, store, b := startWatchedBucket(t)
	src, target := filepath.Join(b.Location, "movie"), t.TempDir()
	require.NoError(t, os.WriteFile(src, []byte("previous"), 0600))
	b.Backups = db.Backups{{Location: target}}
	require.NoError(t, store.UpdateBucket(&b))
	s.bucketMu.Lock()
	err := s.configureBucket(&b, "")
	s.bucketMu.Unlock()
	require.NoError(t, err)
	mirror := filepath.Join(target, "movie")
	require.Eventually(t, func() bool { data, err := os.ReadFile(mirror); return err == nil && string(data) == "previous" }, 6*time.Second, 30*time.Millisecond)

	writer, err := os.Create(src)
	require.NoError(t, err)
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			if _, err := writer.Write([]byte("new")); err != nil {
				done <- err
				return
			}
			select {
			case <-stop:
				done <- writer.Close()
				return
			case <-time.After(25 * time.Millisecond):
			}
		}
	}()
	s.queueScheduledBuckets(false)
	deferred := assert.Eventually(t, func() bool {
		s.bucketMu.Lock()
		defer s.bucketMu.Unlock()
		return s.buckets[b.ID].retrySync != nil
	}, 6*time.Second, 30*time.Millisecond)
	close(stop)
	require.NoError(t, <-done)
	require.True(t, deferred)
	previous, err := os.ReadFile(mirror)
	require.NoError(t, err)
	require.Equal(t, "previous", string(previous))
	want, err := os.ReadFile(src)
	require.NoError(t, err)
	require.Eventually(t, func() bool { got, err := os.ReadFile(mirror); return err == nil && bytes.Equal(got, want) }, 36*time.Second, 100*time.Millisecond)
}
