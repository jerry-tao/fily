package fily

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jerry-tao/fily/pkg/db"
	"github.com/jerry-tao/fily/pkg/fs"
	"github.com/jerry-tao/fily/pkg/synced"
	"github.com/stretchr/testify/require"
)

type pausedIndex struct {
	fs.FileSystem
	started chan struct{}
	release chan struct{}
}

func TestManualBucketTasksCoalescePerBucket(t *testing.T) {
	// Hold the worker in an incremental index. A manual full scan and backup
	// must both wait their turn, regardless of how many requests arrive.
	w := &bucketWorker{running: true, activeTask: indexPathsTask, syncer: &synced.Service{}}
	other := &bucketWorker{}
	s := &Service{buckets: map[int]*bucketWorker{1: w, 2: other}}
	for i := 0; i < 2; i++ {
		require.NoError(t, s.queueBucketTask(1, true))
		require.NoError(t, s.queueBucketTask(1, false))
	}
	index, backup := s.bucketActivity()
	require.Equal(t, 1, index.Running)
	require.Equal(t, 1, index.Pending)
	require.Equal(t, 1, backup.Pending)
	require.False(t, other.running || other.indexPending || other.syncPending)
	require.Error(t, s.queueBucketTask(2, false))

	w.activeTask, w.indexPending = indexJobName, false
	require.NoError(t, s.queueBucketTask(1, true))
	require.False(t, w.indexPending)
	w.activeTask, w.syncPending = syncJobName, false
	require.NoError(t, s.queueBucketTask(1, false))
	require.False(t, w.syncPending)
}

func (f *pausedIndex) IndexBucketChanges(string) (fs.IndexChanges, error) {
	close(f.started)
	<-f.release
	return fs.IndexChanges{}, nil
}

// Hold the initial index open while a timer fires and the configuration changes.
// Only the last saved target should be used when backup work actually starts.
func TestBucketReloadReplacesPendingBackup(t *testing.T) {
	for _, remove := range []bool{false, true} {
		name := "replace"
		if remove {
			name = "remove"
		}
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			source := filepath.Join(root, "source")
			require.NoError(t, os.Mkdir(source, 0755))
			require.NoError(t, os.WriteFile(filepath.Join(source, "doc"), []byte("contents"), 0600))
			index := &pausedIndex{started: make(chan struct{}), release: make(chan struct{})}
			database, err := db.Initialize(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, database.Close()) })
			s := &Service{db: database, fs: index, buckets: make(map[int]*bucketWorker)}
			// Release and drain even if an assertion fails while the index is paused.
			release := sync.OnceFunc(func() { close(index.release) })
			t.Cleanup(func() {
				release()
				s.bucketMu.Lock()
				for _, w := range s.buckets {
					w.cancelWatch()
				}
				s.buckets = nil
				s.bucketMu.Unlock()
				s.watchers.Wait()
				s.workers.Wait()
			})
			key, err := synced.GenerateKey()
			require.NoError(t, err)
			old := filepath.Join(root, "old")
			id, err := fs.BindBucketMarker(source, "")
			require.NoError(t, err)
			b := db.Bucket{MarkerID: id, ID: 1, Name: "docs", Location: source, Backups: db.Backups{{Location: old}}}
			configure := func() error {
				s.bucketMu.Lock()
				defer s.bucketMu.Unlock()
				return s.configureBucket(&b, key)
			}
			require.NoError(t, configure())
			select {
			case <-index.started:
			case <-time.After(5 * time.Second):
				t.Fatal("index did not start")
			}
			s.queueScheduledBuckets(false)
			indexTask, syncTask := s.bucketActivity()
			require.Equal(t, 1, indexTask.Running)
			require.Zero(t, indexTask.Pending)
			require.Zero(t, syncTask.Running)
			require.Equal(t, 1, syncTask.Pending)
			target := filepath.Join(root, "replacement")
			b.Backups = db.Backups{{Location: target, Encrypted: true}}
			require.NoError(t, configure())
			if remove {
				b.Backups = nil
				require.NoError(t, configure())
			}
			release()
			s.workers.Wait()
			indexTask, syncTask = s.bucketActivity()
			require.Zero(t, indexTask.Running+indexTask.Pending+syncTask.Running+syncTask.Pending)
			notifications, err := database.RecentNotifications()
			require.NoError(t, err)
			if remove {
				require.Len(t, notifications, 1)
			} else {
				require.Len(t, notifications, 2)
				require.Equal(t, "备份同步完成", notifications[0].Title)
			}
			require.Equal(t, "存储桶索引完成", notifications[len(notifications)-1].Title)
			runs, err := database.RecentTaskRuns()
			require.NoError(t, err)
			require.Len(t, runs, len(notifications))
			require.Equal(t, indexJobName, runs[len(runs)-1].Name)
			if !remove {
				require.Equal(t, syncJobName, runs[0].Name)
			}
			for i, run := range runs {
				require.Equal(t, db.TaskSuccess, run.Status)
				require.Equal(t, notifications[i].Content, run.Summary)
			}
			require.NoDirExists(t, old)
			if remove {
				require.NoDirExists(t, target)
				return
			}
			reader, err := synced.NewService(&synced.Config{Encrypt: synced.EncryptConfig{Key: key}})
			require.NoError(t, err)
			restored := filepath.Join(root, "restored")
			_, err = reader.Restore(target, restored)
			require.NoError(t, err)
			data, err := os.ReadFile(filepath.Join(restored, "doc"))
			require.NoError(t, err)
			require.Equal(t, "contents", string(data))
		})
	}
}
